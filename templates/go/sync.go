//purity:shell

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func storageClient() (*minio.Client, error) {
	endpoint := ptrIfSet("WHISK_STORAGE_ENDPOINT")
	if endpoint == nil {
		return nil, nil
	}
	u, err := url.Parse(*endpoint)
	if err != nil {
		return nil, err
	}
	return minio.New(u.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(os.Getenv("WHISK_STORAGE_ACCESS_KEY"), os.Getenv("WHISK_STORAGE_SECRET_KEY"), ""),
		Secure:       u.Scheme == "https",
		Region:       os.Getenv("WHISK_STORAGE_REGION"),
		BucketLookup: minio.BucketLookupPath,
	})
}

func treeKey(tree, rel string) string {
	return os.Getenv("WHISK_STORAGE_PREFIX") + "trees/" + tree + "/" + rel
}

func indexKey(tree string) string {
	return os.Getenv("WHISK_STORAGE_PREFIX") + "trees/" + tree + ".index.json"
}

func PullTree(ctx context.Context, c *minio.Client, tree, dir string) error {
	remote, err := readIndex(ctx, c, tree)
	if err != nil {
		return err
	}
	local, err := hashDir(dir)
	if err != nil {
		return err
	}
	for _, rel := range changedFiles(remote, local) {
		target, err := treePath(dir, rel)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := c.FGetObject(ctx, os.Getenv("WHISK_STORAGE_BUCKET"), treeKey(tree, rel), target, minio.GetObjectOptions{}); err != nil {
			return err
		}
	}
	for _, rel := range droppedFiles(local, remote) {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(rel))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func PushTree(ctx context.Context, c *minio.Client, tree, dir string) error {
	remote, err := readIndex(ctx, c, tree)
	if err != nil {
		return err
	}
	local, err := hashDir(dir)
	if err != nil {
		return err
	}
	bucket := os.Getenv("WHISK_STORAGE_BUCKET")
	for _, rel := range changedFiles(local, remote) {
		if _, err := c.FPutObject(ctx, bucket, treeKey(tree, rel), filepath.Join(dir, filepath.FromSlash(rel)), minio.PutObjectOptions{}); err != nil {
			return err
		}
	}
	body, err := json.Marshal(local)
	if err != nil {
		return err
	}
	if _, err := c.PutObject(ctx, bucket, indexKey(tree), bytes.NewReader(body), int64(len(body)), minio.PutObjectOptions{ContentType: "application/json"}); err != nil {
		return err
	}
	for _, rel := range droppedFiles(remote, local) {
		if err := c.RemoveObject(ctx, bucket, treeKey(tree, rel), minio.RemoveObjectOptions{}); err != nil {
			return err
		}
	}
	return nil
}

func readIndex(ctx context.Context, c *minio.Client, tree string) (treeIndex, error) {
	obj, err := c.GetObject(ctx, os.Getenv("WHISK_STORAGE_BUCKET"), indexKey(tree), minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer obj.Close()
	body, err := io.ReadAll(obj)
	return decodeIndex(body, err)
}

func hashDir(dir string) (treeIndex, error) {
	out := treeIndex{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == dir {
			return filepath.SkipDir
		}
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		sum, err := fileSHA256(p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = sum
		return nil
	})
	return out, err
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
