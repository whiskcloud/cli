//purity:shell

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/minio/minio-go/v7"
)

func diagStorage(w http.ResponseWriter) *minio.Client {
	c, err := storageClient()
	if err != nil {
		writeJSON(w, 500, map[string]any{"configured": true, "error": err.Error()})
		return nil
	}
	if c == nil {
		writeJSON(w, 200, map[string]any{"configured": false})
		return nil
	}
	return c
}

func storeRoute(w http.ResponseWriter, req *http.Request) {
	c := diagStorage(w)
	if c == nil {
		return
	}
	bucket := os.Getenv("WHISK_STORAGE_BUCKET")
	out := map[string]any{"configured": true, "bucket": bucket, "prefix": os.Getenv("WHISK_STORAGE_PREFIX")}
	for _, ask := range storeAsks(req.URL.Query()) {
		out[ask.op] = storeOutcome(boundedStoreCall(req.Context(), c, bucket, ask))
	}
	writeJSON(w, 200, out)
}

func boundedStoreCall(parent context.Context, c *minio.Client, bucket string, ask storeAsk) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	return storeCall(ctx, c, bucket, ask)
}

func storeCall(ctx context.Context, c *minio.Client, bucket string, ask storeAsk) error {
	switch ask.op {
	case "put", "over":
		body := []byte(storeBody(ask.op))
		_, err := c.PutObject(ctx, bucket, ask.name, bytes.NewReader(body), int64(len(body)), minio.PutObjectOptions{ContentType: "text/plain"})
		return err
	case "get":
		_, err := readObject(ctx, c, bucket, ask.name)
		return err
	case "whole":
		held, err := readObject(ctx, c, bucket, ask.name)
		return errors.Join(err, storeWhole(held, err))
	case "delete":
		return c.RemoveObject(ctx, bucket, ask.name, minio.RemoveObjectOptions{})
	default:
		return listObjects(ctx, c, bucket, listPrefix(ask.name))
	}
}

func readObject(ctx context.Context, c *minio.Client, bucket, name string) ([]byte, error) {
	o, err := c.GetObject(ctx, bucket, name, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer o.Close()
	return io.ReadAll(o)
}

func listObjects(ctx context.Context, c *minio.Client, bucket, prefix string) error {
	for o := range c.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: prefix, MaxKeys: 10}) {
		if o.Err != nil {
			return o.Err
		}
	}
	return nil
}
