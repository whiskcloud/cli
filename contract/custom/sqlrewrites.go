package custom

import (
	"slices"

	"github.com/whisk-run/contract/over"
)

func SQLRewrites(sql string) []SQLMove {
	ops := over.Flat(sqlStatements(sqlTokens(upOnly(sql))), func(st []sqlToken) []sqlOp {
		return slices.Concat(rewriteOps(st), statementOps(st))
	})
	return over.Flat(sqlReplay(ops), func(s sqlScan) []SQLMove {
		if s.moved && s.move.rewritten {
			return []SQLMove{s.move.SQLMove}
		}
		return nil
	})
}

func rewriteOps(st []sqlToken) []sqlOp {
	c, ok := sqlCursor{t: st}.words("alter", "table")
	if !ok {
		return nil
	}
	line := c.line()
	name, after, named := c.past("if", "exists").past("only").name()
	if !named {
		return nil
	}
	return over.Flat(after.skipParens().pastPunct("*").actions(), func(a sqlCursor) []sqlOp { return retypeOps(a, name, line) })
}

func retypeOps(a sqlCursor, table string, line int) []sqlOp {
	altered, ok := a.words("alter")
	if !ok {
		return nil
	}
	col, after, named := altered.past("column").ident()
	if !named {
		return nil
	}
	if typed, ok := after.words("type"); ok {
		return []sqlOp{{kind: opRewrite, of: table, what: col, line: typed.lineOr(line)}}
	}
	if typed, ok := after.words("set", "data", "type"); ok {
		return []sqlOp{{kind: opRewrite, of: table, what: col, line: typed.lineOr(line)}}
	}
	return nil
}
