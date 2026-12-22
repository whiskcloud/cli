//purity:shell

package main

import (
	"context"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"
)

func cache() *redis.Client {
	url := ptrIfSet("WHISK_KV_URL")
	if url == nil {
		return nil
	}
	opts, err := redis.ParseURL(*url)
	if err != nil {
		return nil
	}
	return redis.NewClient(opts)
}

func kvRoute(w http.ResponseWriter, req *http.Request) {
	c := cache()
	if c == nil {
		writeJSON(w, 200, map[string]any{"configured": false})
		return
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()

	ask := kvAskFrom(req.URL.Query())
	if err := kvWrite(ctx, c, ask); err != nil {
		writeJSON(w, 500, map[string]any{"configured": true, "error": err.Error()})
		return
	}
	value, err := kvValue(c.Get(ctx, ask.key).Result())
	if err != nil {
		writeJSON(w, 500, map[string]any{"configured": true, "error": err.Error()})
		return
	}
	found := map[string]any{"configured": true, "key": ask.key, "value": value}
	writeJSON(w, 200, merged(merged(found, kvWritten(ask)), kvStats(ctx, c)))
}

func kvWrite(ctx context.Context, c *redis.Client, ask kvAsk) error {
	if ask.value == nil {
		return nil
	}
	return c.Set(ctx, ask.key, *ask.value, ask.ttl).Err()
}

func kvStats(ctx context.Context, c *redis.Client) map[string]any {
	visits, visitsErr := c.Incr(ctx, "diag:visits").Result()
	keys, keysErr := c.DBSize(ctx).Result()
	config, configErr := c.ConfigGet(ctx, "maxmemory-policy").Result()
	counts := merged(ifKnown("visits", visits, visitsErr), ifKnown("keys", keys, keysErr))
	return merged(counts, ifKnown("policy", config["maxmemory-policy"], configErr))
}
