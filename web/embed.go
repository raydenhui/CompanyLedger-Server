package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"sort"
	"sync"
)

//go:embed static/*
var staticFiles embed.FS

var (
	assetHashOnce sync.Once
	cachedHash    string
)

// StaticFS returns the embedded static web asset filesystem rooted at static/.
func StaticFS() fs.FS {
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}
	return sub
}

// AssetHash returns a short content hash over all embedded static assets for cache busting.
func AssetHash() string {
	assetHashOnce.Do(func() {
		fsys := StaticFS()
		var names []string
		_ = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			names = append(names, path)
			return nil
		})
		sort.Strings(names)
		h := sha256.New()
		for _, name := range names {
			b, err := fs.ReadFile(fsys, name)
			if err != nil {
				continue
			}
			h.Write([]byte(name))
			h.Write([]byte{0})
			h.Write(b)
			h.Write([]byte{0})
		}
		cachedHash = hex.EncodeToString(h.Sum(nil))[:12]
	})
	return cachedHash
}
