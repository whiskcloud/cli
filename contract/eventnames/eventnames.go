package eventnames

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

func Namespace(appID, name string) string {
	if appID == "" || strings.HasPrefix(name, appID+"/") {
		return name
	}
	return appID + "/" + name
}

func Bare(appID, name string) string { return strings.TrimPrefix(name, appID+"/") }

const (
	CronRunPrefix  = "whisk/cron.run."
	ScheduledTimer = "inngest/scheduled.timer"
)

func scheduled(appID string, v any) (any, bool) {
	return walkEvents(v, func(name string) (string, bool) {
		if strings.HasPrefix(Bare(appID, name), CronRunPrefix) {
			return ScheduledTimer, true
		}
		return name, false
	})
}

func stripped(appID string, v any) (any, bool) {
	prefix := appID + "/"
	return walkEvents(v, func(name string) (string, bool) {
		if !strings.HasPrefix(name, prefix) {
			return name, false
		}
		if bare := strings.TrimPrefix(name, prefix); !strings.HasPrefix(bare, CronRunPrefix) {
			return bare, true
		}
		return ScheduledTimer, true
	})
}

type walked struct {
	value   any
	changed bool
}

func changedAny(ws []walked) bool {
	return slices.ContainsFunc(ws, func(w walked) bool { return w.changed })
}

func walkEvents(v any, rename func(string) (string, bool)) (any, bool) {
	switch x := v.(type) {
	case map[string]any:
		keys := slices.Sorted(maps.Keys(x))
		children := over.Map(keys, func(k string) walked { return walkField(x, k, rename) })
		return maps.Collect(func(yield func(string, any) bool) {
			for i, k := range keys {
				if !yield(k, children[i].value) {
					return
				}
			}
		}), changedAny(children)
	case []any:
		children := over.Map(x, func(child any) walked {
			next, changed := walkEvents(child, rename)
			return walked{next, changed}
		})
		return over.Map(children, func(w walked) any { return w.value }), changedAny(children)
	}
	return v, false
}

func walkField(obj map[string]any, key string, rename func(string) (string, bool)) walked {
	if name, ok := obj[key].(string); ok && key == "name" {
		if _, event := obj["data"]; event {
			if next, renamed := rename(name); renamed {
				return walked{next, true}
			}
		}
	}
	next, changed := walkEvents(obj[key], rename)
	return walked{next, changed}
}

const waitOp = "WaitForEvent"

func prefixedWaits(appID string, v any, dropped bool) ([]any, bool) {
	ops, list := v.([]any)
	if !list || appID == "" {
		return nil, false
	}
	next, changed := prefixOps(appID, ops)
	return next, changed || dropped
}

func prefixedCheckpoint(appID string, v any, dropped bool) (map[string]any, bool) {
	call, obj := v.(map[string]any)
	if !obj || appID == "" {
		return nil, false
	}
	canonical, renamed := canonicalKeys(call, "steps")
	ops, list := canonical["steps"].([]any)
	if !list {
		return nil, false
	}
	next, changed := prefixOps(appID, ops)
	return with(canonical, "steps", next), changed || renamed || dropped
}

func prefixOps(appID string, ops []any) ([]any, bool) {
	each := over.Map(ops, func(raw any) walked { return prefixOp(appID, raw) })
	return over.Map(each, func(w walked) any { return w.value }), changedAny(each)
}

func prefixOp(appID string, raw any) walked {
	given, ok := raw.(map[string]any)
	if !ok {
		return walked{raw, false}
	}
	op, renamed := canonicalKeys(given, "op", "name", "opts")
	opts, hasOpts := op["opts"].(map[string]any)
	if !hasOpts {
		return prefixWait(appID, op, renamed)
	}
	canonical, inside := canonicalKeys(opts, "event")
	return prefixWait(appID, with(op, "opts", canonical), renamed || inside)
}

func prefixWait(appID string, op map[string]any, changed bool) walked {
	if code, _ := op["op"].(string); !strings.EqualFold(code, waitOp) {
		return walked{op, changed}
	}
	if opts, ok := op["opts"].(map[string]any); ok {
		if event, ok := opts["event"].(string); ok && event != "" {
			next, renamed := namespaced(appID, opts, "event")
			return walked{with(op, "opts", next), changed || renamed}
		}
	}
	next, renamed := namespaced(appID, op, "name")
	return walked{next, changed || renamed}
}

func namespaced(appID string, m map[string]any, key string) (map[string]any, bool) {
	name, ok := m[key].(string)
	if !ok || name == "" || name == Namespace(appID, name) {
		return m, false
	}
	return with(m, key, Namespace(appID, name)), true
}

func with(m map[string]any, key string, value any) map[string]any {
	keys := slices.Concat(slices.Sorted(maps.Keys(without(m, []string{key}))), []string{key})
	return over.Table(keys, func(k string) (string, any) {
		if k == key {
			return k, value
		}
		return k, m[k]
	})
}

type keyed struct {
	m       map[string]any
	changed bool
}

func canonicalKeys(m map[string]any, fields ...string) (map[string]any, bool) {
	done := over.Fold(fields, keyed{m: m}, canonicalKey)
	return done.m, done.changed
}

func canonicalKey(k keyed, field string) keyed {
	found := over.Keep(slices.Sorted(maps.Keys(k.m)), func(key string) bool { return strings.EqualFold(key, field) })
	switch {
	case len(found) > 1:
		return keyed{without(k.m, found), true}
	case len(found) == 1 && found[0] != field:
		return keyed{with(without(k.m, found), field, k.m[found[0]]), true}
	}
	return k
}

func without(m map[string]any, keys []string) map[string]any {
	kept := over.Keep(slices.Sorted(maps.Keys(m)), func(k string) bool { return !slices.Contains(keys, k) })
	return over.Table(kept, func(k string) (string, any) { return k, m[k] })
}

func decode(body []byte) (v any, dropped, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	v, dropped, err := decodeValue(dec)
	if err != nil {
		return nil, false, false
	}
	return v, dropped, true
}

func decodeValue(dec *json.Decoder) (any, bool, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, false, err
	}
	switch tok {
	case json.Delim('['):
		return decodeList(dec)
	case json.Delim('{'):
		return decodeObject(dec)
	}
	return tok, false, nil
}

func decodeList(dec *json.Decoder) (any, bool, error) {
	list, dropped := []any{}, false
	for dec.More() {
		child, d, err := decodeValue(dec)
		if err != nil {
			return nil, false, err
		}
		list, dropped = append(list, child), dropped || d
	}
	_, err := dec.Token()
	return list, dropped, err
}

func decodeObject(dec *json.Decoder) (any, bool, error) {
	obj, repeated, dropped := map[string]any{}, map[string]bool{}, false
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, false, err
		}
		k, _ := key.(string)
		child, d, err := decodeValue(dec)
		if err != nil {
			return nil, false, err
		}
		if _, seen := obj[k]; seen {
			repeated[k] = true
		}
		obj[k], dropped = child, dropped || d
	}
	if _, err := dec.Token(); err != nil {
		return nil, false, err
	}
	for k := range repeated {
		delete(obj, k)
	}
	return obj, dropped || len(repeated) > 0, nil
}
