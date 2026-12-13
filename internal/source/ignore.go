package source

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
)

const (
	rumptyIgnoreFile = ".rumptyignore"
	gitIgnoreFile    = ".gitignore"
)

var alwaysSkipped = map[string]bool{".git": true, "node_modules": true, ".rumpty": true}

type ignoreRule struct {
	base     string
	segments []string
	negate   bool
	dirOnly  bool
	anchored bool
}

func parseIgnore(data []byte, base string) []ignoreRule {
	var rules []ignoreRule
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimRight(strings.TrimSuffix(scanner.Text(), "\r"), " \t")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		rule := ignoreRule{base: base}
		switch {
		case strings.HasPrefix(line, "!"):
			rule.negate = true
			line = line[1:]
		case strings.HasPrefix(line, `\!`), strings.HasPrefix(line, `\#`):
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			rule.dirOnly = true
			line = strings.TrimRight(line, "/")
		}
		if line == "" {
			continue
		}
		rule.anchored = strings.Contains(line, "/")
		rule.segments = strings.Split(strings.ReplaceAll(strings.TrimPrefix(line, "/"), "[!", "[^"), "/")
		rules = append(rules, rule)
	}
	return rules
}

func readIgnoreFile(file, base string) ([]ignoreRule, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseIgnore(data, base), nil
}

func (r *ignoreRule) matches(rel string, isDir bool) bool {
	if r.dirOnly && !isDir {
		return false
	}
	if r.base != "" {
		if !strings.HasPrefix(rel, r.base+"/") {
			return false
		}
		rel = rel[len(r.base)+1:]
	}
	if !r.anchored {
		ok, err := path.Match(r.segments[0], path.Base(rel))
		return err == nil && ok
	}
	return matchSegments(r.segments, strings.Split(rel, "/"))
}

func matchSegments(pattern, name []string) bool {
	if len(pattern) == 0 {
		return len(name) == 0
	}
	if pattern[0] == "**" {
		for i := 0; i <= len(name); i++ {
			if matchSegments(pattern[1:], name[i:]) {
				return true
			}
		}
		return false
	}
	if len(name) == 0 {
		return false
	}
	ok, err := path.Match(pattern[0], name[0])
	return err == nil && ok && matchSegments(pattern[1:], name[1:])
}

func ignored(rules []ignoreRule, rel string, isDir bool) bool {
	result := false
	for i := range rules {
		if rules[i].matches(rel, isDir) {
			result = !rules[i].negate
		}
	}
	return result
}
