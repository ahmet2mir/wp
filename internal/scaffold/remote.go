package scaffold

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	getter "github.com/hashicorp/go-getter/v2"
)

// RemoteSpec is a template fetched with HashiCorp go-getter, in the syntax
// Terraform uses for module sources:
//
//	git@gitlab.example.com:group/templates.git//chart?ref=v1.2.0
//	git::https://gitlab.example.com/group/chart.git?ref=main
//	github.com/org/templates//terraform
//	https://example.com/templates.tar.gz//chart
//
// "//dir" selects a sub-directory, "?ref=" a tag, branch or commit.
type RemoteSpec struct {
	Src string
}

// IsRemote reports whether a template reference is a go-getter source
// rather than a template name or a local directory (./x, ../x, /x, ~/x).
func IsRemote(s string) bool {
	switch {
	case s == "", strings.HasPrefix(s, "."), strings.HasPrefix(s, "/"), strings.HasPrefix(s, "~"):
		return false
	case strings.Contains(s, "::"):
		return true // forced getter: git::, http::
	}
	for _, p := range []string{"git@", "ssh://", "https://", "http://", "git://", "file://"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	// Host shorthands go-getter detects: github.com/org/repo, gitlab.com/...
	return strings.Contains(s, "/") || strings.HasSuffix(strings.SplitN(s, "?", 2)[0], ".git")
}

// Name is a short name: the sub-directory, else the repository or archive
// name.
func (r RemoteSpec) Name() string {
	src, sub := getter.SourceDirSubdir(r.Src)
	if sub != "" {
		return path.Base(strings.SplitN(sub, "?", 2)[0])
	}
	src = strings.SplitN(src, "?", 2)[0]
	if i := strings.Index(src, "::"); i >= 0 {
		src = src[i+2:]
	}
	name := path.Base(strings.ReplaceAll(src, ":", "/"))
	for _, ext := range []string{".git", ".tar.gz", ".tgz", ".zip"} {
		name = strings.TrimSuffix(name, ext)
	}
	return name
}

// CacheDir is where remote templates are downloaded ($WP_CACHE, else
// ~/.cache/wp/templates).
func CacheDir() string {
	if d := os.Getenv("WP_CACHE"); d != "" {
		return d
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "wp-templates")
	}
	return filepath.Join(dir, "wp", "templates")
}

func (r RemoteSpec) cachePath() string {
	sum := sha256.Sum256([]byte(r.Src))
	return filepath.Join(CacheDir(), hex.EncodeToString(sum[:8])+"-"+r.Name())
}

// Cached reports whether the template is already downloaded.
func (r RemoteSpec) Cached() bool {
	_, err := os.Stat(r.cachePath())
	return err == nil
}

// Fetch returns the local directory of the template, downloading it when it
// is not cached yet, or again when update is set: the cache is only
// refreshed on demand (`wp templates --update`).
func (r RemoteSpec) Fetch(ctx context.Context, update bool) (string, error) {
	dst := r.cachePath()
	if _, err := os.Stat(dst); err == nil && !update {
		return dst, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dst), ".get-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	pwd, _ := os.Getwd()
	target := filepath.Join(tmp, "t") // go-getter rewrites req.Dst for //subdir
	req := &getter.Request{
		Src:     r.Src,
		Dst:     target,
		Pwd:     pwd,
		GetMode: getter.ModeDir,
		Copy:    true, // never symlink a local source into the cache
	}
	if _, err := getter.DefaultClient.Get(ctx, req); err != nil {
		return "", fmt.Errorf("template %s: %w", r.Src, err)
	}
	if err := os.RemoveAll(dst); err != nil {
		return "", err
	}
	if err := os.Rename(target, dst); err != nil {
		return "", err
	}
	return dst, nil
}
