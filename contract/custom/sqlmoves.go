package custom

import (
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

type SQLMove struct {
	Name string `json:"name"`
	To   string `json:"to,omitempty"`
	Line int    `json:"line"`
}

func SQLMoves(sql string) []SQLMove {
	states := sqlReplay(over.Flat(sqlStatements(sqlTokens(upOnly(sql))), statementOps))
	made := states[len(states)-1].made
	kept := over.Keep(sqlFound(states), func(m sqlMoveAt) bool {
		here, _ := made.get(m.Name)
		return !(m.replaceable && here)
	})
	return over.Map(kept, func(m sqlMoveAt) SQLMove { return m.SQLMove })
}

func upOnly(sql string) string {
	lines := strings.Split(sql, "\n")
	down := over.Scan(lines, false, func(_ int, down bool, l string) bool {
		switch strings.ToLower(strings.Join(strings.Fields(l), " ")) {
		case "-- +goose down", "-- migrate:down":
			return true
		case "-- +goose up", "-- migrate:up":
			return false
		}
		return down
	})
	return strings.Join(over.MapAt(lines, func(i int, l string) string {
		if down[i+1] {
			return ""
		}
		return l
	}), "\n")
}

type sqlOpKind byte

const (
	opMade sqlOpKind = iota
	opGone
	opRewrite
)

type sqlOp struct {
	kind         sqlOpKind
	of, what, to string
	line         int
	replaceable  bool
}

func made(name string) []sqlOp { return []sqlOp{{kind: opMade, what: name}} }

func gone(of, what, to string, line int, replaceable bool) []sqlOp {
	return []sqlOp{{kind: opGone, of: of, what: what, to: to, line: line, replaceable: replaceable}}
}

type sqlScan struct {
	made  *tree[bool]
	was   *tree[string]
	moved bool
	move  sqlMoveAt
}

type sqlMoveAt struct {
	SQLMove
	replaceable bool
	rewritten   bool
}

func sqlReplay(ops []sqlOp) []sqlScan {
	return over.Scan(ops, sqlScan{}, func(_ int, s sqlScan, op sqlOp) sqlScan { return s.apply(op) })
}

func sqlFound(states []sqlScan) []sqlMoveAt {
	return over.Map(over.Keep(states, func(s sqlScan) bool { return s.moved }), func(s sqlScan) sqlMoveAt { return s.move })
}

func (s sqlScan) apply(op sqlOp) sqlScan {
	switch op.kind {
	case opMade:
		return sqlScan{made: s.made.put(op.what, true), was: s.was}
	case opRewrite:
		return s.rewrite(op)
	default:
		return s.gone(op)
	}
}

func (s sqlScan) rewrite(op sqlOp) sqlScan {
	if here, _ := s.made.get(op.of); here {
		return sqlScan{made: s.made, was: s.was}
	}
	return sqlScan{made: s.made, was: s.was, moved: true, move: sqlMoveAt{SQLMove: SQLMove{Name: op.of + "." + op.what, Line: op.line}, rewritten: true}}
}

func (s sqlScan) gone(op sqlOp) sqlScan {
	name := qualified(op.of, op.what)
	here, _ := s.made.get(name)
	owner, _ := s.made.get(op.of)
	left := s.made.put(name, false)
	if here || op.of != "" && owner {
		if op.to != "" {
			return sqlScan{made: left.put(op.to, true), was: s.was}
		}
		return sqlScan{made: left, was: s.was}
	}
	before := s.formerly(op.of, op.what, name)
	return sqlScan{made: left, was: s.remembered(op.to, before), moved: true, move: sqlMoveAt{SQLMove: SQLMove{before, op.to, op.line}, replaceable: op.replaceable}}
}

func qualified(of, what string) string {
	if of == "" {
		return what
	}
	return of + "." + what
}

func (s sqlScan) remembered(to, before string) *tree[string] {
	if to == "" {
		return s.was
	}
	return s.was.put(to, before)
}

func (s sqlScan) formerly(of, what, name string) string {
	if w, ok := s.was.get(name); ok {
		return w
	}
	if of == "" {
		return name
	}
	if w, ok := s.was.get(of); ok {
		return w + "." + what
	}
	return of + "." + what
}

func statementOps(t []sqlToken) []sqlOp {
	c := sqlCursor{t: t}
	if after, ok := c.words("drop"); ok {
		return dropOps(after)
	}
	if after, ok := c.words("alter"); ok {
		return alterOps(after)
	}
	if after, ok := c.words("create"); ok {
		return createOps(after)
	}
	return nil
}

var replaceableKinds = []string{"view", "function", "procedure", "type", "domain"}

func (c sqlCursor) kind() (string, sqlCursor) {
	start := c.past("materialized")
	for _, k := range slices.Concat([]string{"table"}, replaceableKinds) {
		if after, ok := start.words(k); ok {
			return k, after
		}
	}
	return "", start
}

func droppedKind(c sqlCursor) (string, sqlCursor) {
	kind, after := c.kind()
	if kind != "" {
		return kind, after
	}
	if schema, ok := after.words("schema"); ok {
		return "table", schema
	}
	return "", after
}

type listed struct {
	at   sqlCursor
	done bool
}

func dropOps(c sqlCursor) []sqlOp {
	line := c.line()
	kind, after := droppedKind(c)
	if kind == "" {
		return nil
	}
	names := over.Unfold(listed{at: after.past("if", "exists")}, func(l listed) (string, listed, bool) {
		if l.done {
			return "", l, false
		}
		name, after, ok := l.at.name()
		if !ok {
			return "", l, false
		}
		next, more := after.skipParens().punct(",")
		return name, listed{next, !more}, true
	})
	return over.Flat(names, func(name string) []sqlOp { return gone("", name, "", line, kind != "table") })
}

func alterOps(c sqlCursor) []sqlOp {
	line := c.line()
	kind, after := c.kind()
	if kind == "" {
		return nil
	}
	name, named, ok := after.past("if", "exists").past("only").name()
	if !ok {
		return nil
	}
	rest := named.skipParens().pastPunct("*")
	if kind != "table" {
		return alterOtherOps(rest, name, kind, line)
	}
	return over.Flat(rest.actions(), func(a sqlCursor) []sqlOp { return actionOps(a, name, line) })
}

func actionOps(a sqlCursor, table string, line int) []sqlOp {
	if after, ok := a.words("set", "schema"); ok {
		if to, _, ok := after.ident(); ok {
			return gone("", table, inSchema(to, table), line, false)
		}
		return nil
	}
	if after, ok := a.words("drop"); ok {
		return dropColumnOps(after, table, line)
	}
	if after, ok := a.words("rename"); ok {
		return renameInTableOps(after, table, line)
	}
	if after, ok := a.words("add"); ok {
		return addColumnOps(after, table)
	}
	return nil
}

func dropColumnOps(a sqlCursor, table string, line int) []sqlOp {
	if _, ok := a.words("constraint"); ok {
		return nil
	}
	col, after, ok := a.past("column").past("if", "exists").ident()
	if !ok {
		return nil
	}
	return gone(table, col, "", after.lineOr(line), false)
}

func addColumnOps(a sqlCursor, table string) []sqlOp {
	for _, w := range []string{"constraint", "primary", "unique", "foreign", "check", "exclude"} {
		if _, ok := a.words(w); ok {
			return nil
		}
	}
	col, _, ok := a.past("column").past("if", "not", "exists").ident()
	if !ok {
		return nil
	}
	return made(table + "." + col)
}

func renameInTableOps(a sqlCursor, table string, line int) []sqlOp {
	if after, ok := a.words("to"); ok {
		if to, _, ok := after.ident(); ok {
			return gone("", table, renamed(table, to), line, false)
		}
		return nil
	}
	if _, ok := a.words("constraint"); ok {
		return nil
	}
	column := a.past("column")
	at := column.lineOr(line)
	col, after, ok := column.ident()
	if !ok {
		return nil
	}
	if to, ok := renamedTo(after); ok {
		return gone(table, col, table+"."+to, at, false)
	}
	return nil
}

func renamedTo(c sqlCursor) (string, bool) {
	after, worded := c.words("to")
	if !worded {
		return "", false
	}
	to, _, named := after.ident()
	return to, named
}

func alterOtherOps(c sqlCursor, name, kind string, line int) []sqlOp {
	if after, ok := c.words("set", "schema"); ok {
		if to, _, ok := after.ident(); ok {
			return gone("", name, inSchema(to, name), line, true)
		}
		return nil
	}
	after, ok := c.words("rename")
	if !ok {
		return nil
	}
	if _, ok := after.words("to"); ok {
		return renameOtherOps(after, name, line)
	}
	if value, ok := after.words("value"); ok && kind == "type" {
		return renameValueOps(value, name, line)
	}
	attribute, _ := after.anyWord("column", "attribute")
	col, rest, named := attribute.ident()
	if !named {
		return nil
	}
	if to, ok := renamedTo(rest); ok {
		return gone(name, col, name+"."+to, line, false)
	}
	return nil
}

func renameOtherOps(c sqlCursor, name string, line int) []sqlOp {
	if to, ok := renamedTo(c); ok {
		return gone("", name, renamed(name, to), line, true)
	}
	return nil
}

func renameValueOps(c sqlCursor, name string, line int) []sqlOp {
	from, after, ok := c.str()
	if !ok {
		return nil
	}
	next, worded := after.words("to")
	if !worded {
		return nil
	}
	to, _, quotedTo := next.str()
	if !quotedTo {
		return nil
	}
	return gone(name, from, name+"."+to, line, false)
}

func renamed(name, to string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[:i+1] + to
	}
	return to
}

func inSchema(schema, name string) string {
	last := name[strings.LastIndex(name, ".")+1:]
	if schema == "public" {
		return last
	}
	return schema + "." + last
}

func createOps(c sqlCursor) []sqlOp {
	start := over.While(c.past("or", "replace"),
		func(c sqlCursor) bool {
			_, ok := c.anyWord("temp", "temporary", "unlogged", "recursive")
			return ok
		},
		func(c sqlCursor) sqlCursor {
			after, _ := c.anyWord("temp", "temporary", "unlogged", "recursive")
			return after
		})
	kind, after := droppedKind(start)
	if kind == "" {
		return nil
	}
	name, _, ok := after.past("if", "not", "exists").name()
	if !ok {
		return nil
	}
	return made(name)
}
