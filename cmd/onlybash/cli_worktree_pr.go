package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/pullrequest"
	"github.com/jymchng/onlybash/internal/worktree"
)

// pullRequestBase fetches the pull request that the value of --worktree names,
// "#123" or an address, and returns the worktree's name and the commit to
// start from. ok is false for a plain name. Whatever repository an address
// names, origin is asked.
func pullRequestBase(ctx context.Context, dir, arg string) (name, base string, ok bool, err error) {
	pr, ok := pullrequest.Parse(arg)
	if !ok || pr.URL == "" && !strings.HasPrefix(strings.TrimSpace(arg), "#") {
		return "", "", false, nil // "123" is a name
	}
	name = fmt.Sprintf("pr-%d", pr.Number)
	if top, err := worktree.Git(ctx, dir, "rev-parse", "--show-toplevel"); err == nil {
		if _, err := os.Lstat(filepath.Join(filepath.FromSlash(top), filepath.FromSlash(worktree.Dir), name, ".git")); err == nil {
			return name, "", true, nil // it is there: opened as it is
		}
	}
	remote, err := worktree.Git(ctx, dir, "remote", "get-url", "origin")
	if err != nil {
		return "", "", true, errs.Errorf("--worktree %s needs the remote origin: %w", arg, err)
	}
	kinds := []string{"pull", "merge-requests"}
	switch host := remoteHost(remote); {
	case host == "github.com", host != "gitlab.com" && pr.URL != "" && !pr.GitLab:
		kinds = kinds[:1]
	case host == "gitlab.com", pr.GitLab:
		kinds = kinds[1:]
	}
	var failed error
	for _, kind := range kinds {
		ref := fmt.Sprintf("refs/onlybash/%s/%d", kind, pr.Number)
		if err := worktree.Fetch(ctx, dir, fmt.Sprintf("+refs/%s/%d/head:%s", kind, pr.Number, ref)); err != nil {
			if failed == nil {
				failed = err
			}
			continue
		}
		commit, err := worktree.Git(ctx, dir, "rev-parse", "--verify", ref+"^{commit}")
		if err != nil {
			return "", "", true, err
		}
		if base != "" && base != commit {
			return "", "", true, errs.Errorf("cannot use PR/MR #%d: origin has a pull request and a merge request with this number, at different commits. Give its address instead", pr.Number)
		}
		base = commit
	}
	if base == "" {
		return "", "", true, errs.Errorf("failed to fetch PR/MR #%d: %w", pr.Number, failed)
	}
	return name, base, true, nil
}

// remoteHost is the host in a remote's address: a URL, or host:path as ssh
// takes it; "" for a path.
func remoteHost(remote string) string {
	if u, err := url.Parse(remote); err == nil && u.Host != "" {
		return strings.ToLower(u.Hostname())
	}
	host, _, ok := strings.Cut(remote, ":")
	if !ok || strings.ContainsAny(host, `/\`) || len(host) < 2 {
		return ""
	}
	return strings.ToLower(host[strings.LastIndex(host, "@")+1:])
}
