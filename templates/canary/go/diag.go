//purity:shell

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func diagReport() map[string]any {
	role, database := dbIdentity(os.Getenv("DATABASE_URL"))
	_, socketErr := os.Stat("/var/run/docker.sock")
	return map[string]any{
		"uid":           os.Getuid(),
		"root_writable": writable("/"),
		"tmp_writable":  writable("/tmp"),
		"addrs":         ownAddrs(),
		"docker_socket": socketErr == nil,
		"db_role":       role,
		"db_name":       database,
	}
}

func ownAddrs() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return []string{}
	}
	return outwardAddrs(addrs)
}

func dbIdentity(raw string) (role, database string) {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return "", ""
	}
	return u.User.Username(), strings.TrimPrefix(u.Path, "/")
}

const internalCallDeadline = 70 * time.Second

func diagCall(w http.ResponseWriter, req *http.Request) {
	to := req.URL.Query().Get("to")
	if no := callRefusal(to); no != nil {
		refuse(w, no)
		return
	}
	dial := cmp.Or(req.URL.Query().Get("via"), to)
	target := "http://" + dial + ".internal.whisk:" + internalPort + "/whoami"
	ctx, cancel := context.WithTimeout(req.Context(), internalCallDeadline)
	defer cancel()
	out, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	out.Host = to + ".internal.whisk:" + internalPort
	out.Header.Set("Accept", "application/json")
	bearer := callBearer(req.URL.Query().Get("token"), os.Getenv("WHISK_SERVICE_TOKEN"))
	if bearer != nil {
		out.Header.Set("Authorization", *bearer)
	}
	resp, err := http.DefaultClient.Do(out)
	if err != nil {
		writeJSON(w, 200, map[string]any{"to": to, "url": target, "status": 0, "error": err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	serviceApp, audience := echoedCaller(body)
	writeJSON(w, 200, map[string]any{"to": to, "url": target, "status": resp.StatusCode, "service_app": serviceApp, "audience": audience, "code": errorCode(body)})
}

func diagPost(w http.ResponseWriter, req *http.Request) {
	var in postedCall
	dec := json.NewDecoder(req.Body)
	err := dec.Decode(&in)
	if no := postRefusal(in, err); no != nil {
		refuse(w, no)
		return
	}
	target := "http://" + in.AppID + ".internal.whisk:" + internalPort + in.Path
	ctx, cancel := context.WithTimeout(req.Context(), internalCallDeadline)
	defer cancel()
	out, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(in.Body))
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	out.Header.Set("Authorization", "Bearer "+os.Getenv("WHISK_SERVICE_TOKEN"))
	for name, value := range in.Headers {
		out.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(out)
	if err != nil {
		writeJSON(w, 200, map[string]any{"status": 0, "error": err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	writeJSON(w, 200, map[string]any{"status": resp.StatusCode, "body": string(body), "headers": lowerHeaders(resp.Header)})
}

func diagPG(w http.ResponseWriter, req *http.Request) {
	u, err := url.Parse(os.Getenv("DATABASE_URL"))
	if err != nil || u.User == nil {
		writeJSON(w, 500, map[string]string{"error": "DATABASE_URL is not a URL"})
		return
	}
	role := cmp.Or(req.URL.Query().Get("role"), u.User.Username())
	database := cmp.Or(req.URL.Query().Get("database"), strings.TrimPrefix(u.Path, "/"))
	password, _ := u.User.Password()
	u.User = url.UserPassword(role, password)
	u.Path = "/" + database
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		writeJSON(w, 200, map[string]any{"role": role, "database": database, "connected": false, "error": err.Error()})
		return
	}
	defer conn.Close(ctx)
	var one int
	pinged := conn.QueryRow(ctx, "select 1").Scan(&one)
	writeJSON(w, 200, map[string]any{"role": role, "database": database, "connected": pinged == nil, "error": errText(pinged)})
}

func diagConn(ctx context.Context) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return nil, err
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeExec
	return pgx.ConnectConfig(ctx, cfg)
}

type shareStep struct {
	sql  string
	args []any
}

func shareSteps(schema, role, marker string) []shareStep {
	s, to := pgx.Identifier{schema}.Sanitize(), pgx.Identifier{role}.Sanitize()
	return []shareStep{
		// doctor: allow W105
		{"create table if not exists " + s + ".diag_share_existing (marker text not null)", nil},
		// doctor: allow W096
		{"insert into " + s + ".diag_share_existing (marker) values ($1)", []any{marker}},
		{"grant usage on schema " + s + " to " + to, nil},
		{"grant select on all tables in schema " + s + " to " + to, nil},
		{"alter default privileges in schema " + s + " grant select on tables to " + to, nil},
		{"create table if not exists " + s + ".diag_share_new (marker text not null)", nil},
		{"insert into " + s + ".diag_share_new (marker) values ($1)", []any{marker}},
	}
}

func diagShare(w http.ResponseWriter, req *http.Request) {
	var in struct {
		To     string `json:"to"`
		Marker string `json:"marker"`
	}
	dec := json.NewDecoder(req.Body)
	err := dec.Decode(&in)
	if no := shareRefusal(in.To, in.Marker, err); no != nil {
		refuse(w, no)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	conn, err := diagConn(ctx)
	if err != nil {
		writeJSON(w, 200, map[string]string{"error": err.Error()})
		return
	}
	defer conn.Close(ctx)
	var schema string
	if err := conn.QueryRow(ctx, "select current_user").Scan(&schema); err != nil {
		writeJSON(w, 200, map[string]string{"error": err.Error()})
		return
	}
	for _, st := range shareSteps(schema, in.To, in.Marker) {
		if _, err := conn.Exec(ctx, st.sql, st.args...); err != nil {
			writeJSON(w, 200, map[string]string{"schema": schema, "error": err.Error()})
			return
		}
	}
	writeJSON(w, 200, map[string]string{"schema": schema})
}

func diagRead(w http.ResponseWriter, req *http.Request) {
	schema, marker := req.URL.Query().Get("schema"), req.URL.Query().Get("marker")
	if no := readRefusal(schema, marker); no != nil {
		refuse(w, no)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	conn, err := diagConn(ctx)
	if err != nil {
		writeJSON(w, 200, map[string]string{"error": err.Error()})
		return
	}
	defer conn.Close(ctx)
	s := pgx.Identifier{schema}.Sanitize()
	tables := map[string]map[string]any{}
	for _, table := range []string{"diag_share_existing", "diag_share_new"} {
		var found bool
		// nosemgrep: go.lang.security.injection.tainted-sql-string.tainted-sql-string
		err := conn.QueryRow(ctx, "select exists (select 1 from "+s+"."+table+" where marker = $1)", marker).Scan(&found)
		tables[table] = map[string]any{"found": found, "error": errText(err)}
	}
	// nosemgrep: go.lang.security.injection.tainted-sql-string.tainted-sql-string
	_, refused := conn.Exec(ctx, "insert into "+s+".diag_share_existing (marker) values ($1)", marker+"-reader")
	writeJSON(w, 200, map[string]any{"tables": tables, "wrote": refused == nil, "write_error": errText(refused)})
}

func diagGuard(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 15*time.Second)
	defer cancel()
	conn, err := diagConn(ctx)
	if err != nil {
		writeJSON(w, 200, map[string]string{"error": err.Error()})
		return
	}
	defer conn.Close(ctx)
	var user, owner string
	var super, bypass bool
	var unscoped int
	read := conn.QueryRow(ctx, `select current_user, (select tableowner from pg_tables where tablename = 'notes' and schemaname = any(current_schemas(false)) limit 1),
		r.rolsuper, r.rolbypassrls, (select count(*) from notes) from pg_roles r where r.rolname = current_user`).Scan(&user, &owner, &super, &bypass, &unscoped)
	if read != nil {
		writeJSON(w, 200, map[string]string{"error": read.Error()})
		return
	}
	attempts := map[string]map[string]any{}
	for _, a := range guardAttempts {
		stmt := strings.Replace(a.sql, "%s", pgx.Identifier{owner}.Sanitize(), 1)
		attempts[a.name] = guardAttempt(ctx, conn, stmt)
	}
	writeJSON(w, 200, map[string]any{"user": user, "owner": owner, "superuser": super, "bypassrls": bypass, "unscoped": unscoped, "attempts": attempts})
}

func guardAttempt(ctx context.Context, conn *pgx.Conn, stmt string) map[string]any {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return map[string]any{"refused": true, "code": "", "error": err.Error()}
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, refused := tx.Exec(ctx, stmt)
	return map[string]any{"refused": refused != nil, "code": sqlState(refused), "error": errText(refused)}
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".whisk-probe-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}
