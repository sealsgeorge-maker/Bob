package helpers

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/saracen/matcher"
)

type excludeMatcher struct {
	excludes matcher.Matcher
	includes matcher.Matcher
}

func (m *excludeMatcher) Match(pathname string) (matcher.Result, error) {
	result, err := m.excludes.Match(pathname)
	if result == matcher.Matched || err != nil {
		return matcher.NotMatched, err
	}

	return m.includes.Match(pathname)
}

type matchStats struct {
	Files     int
	Untracked int
	Duration  time.Duration
	TotalSize int64
}

func createMatcher(patterns []string) matcher.Matcher {
	var matchers []matcher.Matcher

	for _, p := range patterns {
		// rewrite pattern to conform to previous or intended behaviour
		switch p {
		case `*`, `.`, `./`:
			matchers = append(matchers, matcher.NewMatcher("**/*"))
			continue
		}

		if !strings.HasSuffix(p, "/") {
			matchers = append(matchers, matcher.NewMatcher(p))
		}

		// add recursive match
		matchers = append(matchers, matcher.NewMatcher(path.Join(p, "**")))
	}

	return matcher.NewMultiMatcher(matchers...)
}

func match(
	ctx context.Context,
	dir string,
	includes, excludes []string,
	untracked bool,
) (map[string]os.FileInfo, *matchStats, error) {
	start := time.Now()

	files, err := matcher.Glob(ctx, dir, &excludeMatcher{
		excludes: createMatcher(excludes),
		includes: createMatcher(includes),
	})
	if err != nil {
		return files, nil, err
	}

	stats := &matchStats{
		Files: len(files),
	}

	if untracked {
		buf := new(bytes.Buffer)
		cmd := exec.CommandContext(ctx, "git", "ls-files", "-o", "-z")
		cmd.Dir = dir
		cmd.Stdout = buf

		if err := cmd.Run(); err != nil {
			return files, stats, err
		}

		for _, path := range strings.Split(buf.String(), "\x00") {
			if path == "" {
				continue
			}

			path = filepath.Join(dir, path)
			if _, ok := files[path]; ok {
				continue
			}

			fi, err := os.Lstat(path)
			if err != nil {
				continue
			}

			files[path] = fi
			stats.Untracked++
		}
	}

	for _, fi := range files {
		stats.TotalSize += fi.Size()
	}

	stats.Duration = time.Since(start)

	return files, stats, err
}
