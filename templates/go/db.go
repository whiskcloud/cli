package main

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Note struct {
	ID          int64     `json:"id"`
	AuthorID    string    `json:"author_id"`
	AuthorEmail string    `json:"author_email"`
	Body        string    `json:"body"`
	Words       *int      `json:"words"`
	CreatedAt   time.Time `json:"created_at"`
}

type Recorded struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Duplicate bool   `json:"duplicate"`
}

type DB struct{ pool *pgxpool.Pool }

func openDB(ctx context.Context) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(env("DATABASE_URL", ""))
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	traceQueries(cfg.ConnConfig)
	cfg.MaxConns = 5
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &DB{pool: pool}, nil
}

func (d *DB) Close()                         { d.pool.Close() }
func (d *DB) Ping(ctx context.Context) error { return d.pool.Ping(ctx) }

type Caller struct{ Audience, UserID, Email, Agent, Request string }

func agentName(a *Agent) string {
	if a == nil {
		return ""
	}
	return a.Name
}

func callerOf(id Identity) Caller {
	return Caller{Audience: id.Audience, UserID: id.UserID, Email: id.Email, Agent: agentName(id.Agent), Request: id.RequestID}
}

var systemCaller = Caller{Audience: "system"}

func callerSettings(c Caller) (audience, userID string) {
	if c.Audience == "" {
		return "anonymous", c.UserID
	}
	return c.Audience, c.UserID
}

const changedBySQL = `select pg_logical_emit_message(true, 'whisk', json_build_object('who', nullif($1, ''), 'agent', nullif($2, ''), 'request', nullif($3, ''))::text)
  where pg_current_xact_id_if_assigned() is not null`

func (d *DB) AsSystem(ctx context.Context, fn func(pgx.Tx) error) error {
	return d.For(ctx, systemCaller, fn)
}

const noteColumns = `id, author_id, author_email, body, words, created_at`

func (d *DB) ListNotes(ctx context.Context, c Caller, scope Scope) ([]Note, error) {
	notes := []Note{}
	if scope.Kind != "all" && scope.Kind != "owner" {
		return notes, nil
	}
	err := d.For(ctx, c, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `select `+noteColumns+` from notes where $1 = '' or author_id = $1 order by id desc limit 100`, scope.OwnerID)
		got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Note])
		if got != nil {
			notes = got
		}
		return err
	})
	return notes, err
}

func (d *DB) GetNote(ctx context.Context, c Caller, id int64) (Note, bool, error) {
	var note Note
	err := d.For(ctx, c, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `select `+noteColumns+` from notes where id = $1`, id)
		var err error
		note, err = pgx.CollectOneRow(rows, pgx.RowToStructByPos[Note])
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Note{}, false, nil
	}
	return note, err == nil, err
}

func (d *DB) InsertNote(ctx context.Context, c Caller, authorID, authorEmail, body string) (Note, error) {
	var note Note
	err := d.For(ctx, c, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `insert into notes (author_id, author_email, body) values ($1, $2, $3) returning `+noteColumns, authorID, authorEmail, body)
		var err error
		note, err = pgx.CollectOneRow(rows, pgx.RowToStructByPos[Note])
		return err
	})
	return note, err
}

func (d *DB) SetWords(ctx context.Context, c Caller, id int64, words int) error {
	return d.For(ctx, c, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update notes set words = $2 where id = $1`, id, words)
		return err
	})
}

func (d *DB) DeleteNote(ctx context.Context, c Caller, id int64) error {
	return d.For(ctx, c, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from notes where id = $1`, id)
		return err
	})
}

func migrate() error {
	db, err := sql.Open("pgx", env("DATABASE_URL", ""))
	if err != nil {
		return err
	}
	defer db.Close()
	goose.SetBaseFS(migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return goose.Up(db, "migrations")
}
