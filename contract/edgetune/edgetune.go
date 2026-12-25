package edgetune

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/whisk-run/contract/over"
)

type Kind string

const (
	Duration Kind = "duration"
	Count    Kind = "count"
	Bytes    Kind = "bytes"
)

type Knob struct {
	Key, Label        string
	Kind              Kind
	Default, Min, Max int64
}

var Knobs = []Knob{
	{Key: "edge.challenge_lifetime", Label: "How long a proof-of-work challenge the gate hands out stays good", Kind: Duration, Default: int64(10 * time.Minute), Min: int64(time.Minute), Max: int64(time.Hour)},
	{Key: "edge.challenge_base", Label: "The maxnumber of the proof-of-work challenge the gate hands an address that has not been sending", Kind: Count, Default: 100_000, Min: 1_000, Max: 10_000_000},
	{Key: "edge.challenge_free", Label: "Challenges an address solves on one app before the next is made harder", Kind: Count, Default: 3, Min: 1, Max: 100},
	{Key: "edge.challenge_ceiling", Label: "The highest maxnumber the gate raises a sending address's challenge to", Kind: Count, Default: 10_000_000, Min: 10_000, Max: 100_000_000},
	{Key: "edge.challenge_decay", Label: "How long the gate takes to forget one challenge an address solved", Kind: Duration, Default: int64(10 * time.Minute), Min: int64(time.Minute), Max: int64(24 * time.Hour)},
	{Key: "edge.mcp_body_limit", Label: "How much of an MCP request's body the gate reads to judge it", Kind: Bytes, Default: 1 << 20, Min: 64 << 10, Max: 16 << 20},
	{Key: "edge.service_cache_ttl", Label: "How long the gate keeps a service token's decision", Kind: Duration, Default: int64(time.Minute), Min: int64(5 * time.Second), Max: int64(10 * time.Minute)},
	{Key: "edge.trap_strikes", Label: "Probes of the trap's paths within the window that bar an address", Kind: Count, Default: 3, Min: 1, Max: 20},
	{Key: "edge.trap_window", Label: "The window the trap counts an address's probes in", Kind: Duration, Default: int64(10 * time.Minute), Min: int64(time.Minute), Max: int64(time.Hour)},
	{Key: "edge.pass_lifetime", Label: "How long a pass lets a person's browser through a bar", Kind: Duration, Default: int64(24 * time.Hour), Min: int64(time.Hour), Max: int64(30 * 24 * time.Hour)},
	{Key: "edge.person_bar", Label: "The longest an address a person used is barred for", Kind: Duration, Default: int64(time.Hour), Min: int64(time.Minute), Max: int64(24 * time.Hour)},
	{Key: "edge.wake_poll_margin", Label: "How long past the wake timeout the waking page keeps asking", Kind: Duration, Default: int64(15 * time.Second), Min: int64(5 * time.Second), Max: int64(2 * time.Minute)},
	{Key: "edge.cert_call_timeout", Label: "The longest the certificate store waits for the control plane", Kind: Duration, Default: int64(10 * time.Second), Min: int64(2 * time.Second), Max: int64(time.Minute)},
	{Key: "edge.cert_lock_ttl", Label: "How long a certificate lock lasts without being renewed", Kind: Duration, Default: int64(time.Minute), Min: int64(15 * time.Second), Max: int64(10 * time.Minute)},
}

func refusals(values map[string]int64) []string {
	return over.Keep(slices.Sorted(maps.Keys(values)), func(key string) bool { return !allowed(key, values[key]) })
}

func accepted(values map[string]int64) map[string]int64 {
	kept := over.Keep(slices.Sorted(maps.Keys(values)), func(key string) bool { return allowed(key, values[key]) })
	return over.Table(kept, func(key string) (string, int64) { return key, values[key] })
}

func allowed(key string, v int64) bool {
	knob, ok := ByKey(key)
	return ok && v >= knob.Min && v <= knob.Max
}

func ByKey(key string) (Knob, bool) {
	for _, k := range Knobs {
		if k.Key == key {
			return k, true
		}
	}
	return Knob{}, false
}

func (k Knob) in(values map[string]int64) int64 {
	if v, ok := values[k.Key]; ok {
		return v
	}
	return k.Default
}

func named(key string) Knob {
	k, ok := ByKey(key)
	if !ok {
		panic(fmt.Sprintf("edgetune: no knob %q", key))
	}
	return k
}
