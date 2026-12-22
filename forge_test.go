package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRemoteURL(t *testing.T) {
	cases := map[string][2]string{
		"git@github.com:flint-editor/flint.git":                {"github.com", "flint-editor/flint"},
		"https://Shubham076@github.com/flint-editor/flint.git": {"github.com", "flint-editor/flint"},
		"ssh://git@gitlab.acme.dev:2222/platform/team/api":     {"gitlab.acme.dev", "platform/team/api"},
		"https://ghe.corp.example/org/repo":                    {"ghe.corp.example", "org/repo"},
	}
	for in, want := range cases {
		h, p, ok := parseRemoteURL(in)
		if !ok || h != want[0] || p != want[1] {
			t.Errorf("%s: got %q %q %v", in, h, p, ok)
		}
	}
	if _, _, ok := parseRemoteURL("/local/path"); ok {
		t.Error("a local path is no remote")
	}
}

func TestRemotesAndKinds(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	os.WriteFile(filepath.Join(dir, ".git", "config"), []byte(`[core]
	bare = false
[remote "origin"]
	url = git@ghe.corp.example:org/repo.git
	fetch = +refs/heads/*:refs/remotes/origin/*
[remote "upstream"]
	url = https://gitlab.com/group/sub/proj.git
`), 0o644)
	t.Setenv("FLINT_FORGE_GITHUB_HOSTS", "ghe.corp.example")
	rs := remotesOf(dir, nil)
	if len(rs) != 2 {
		t.Fatalf("remotes: %+v", rs)
	}
	if rs[0].Kind != "github" || rs[0].API != "https://ghe.corp.example/api/v3" || rs[0].slug() != "org/repo" {
		t.Errorf("enterprise: %+v", rs[0])
	}
	if rs[1].Kind != "gitlab" || rs[1].Owner != "group/sub" || rs[1].API != "https://gitlab.com/api/v4" {
		t.Errorf("gitlab: %+v", rs[1])
	}
}

func TestGhUsers(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "hosts.yml"), []byte(`github.com:
    git_protocol: https
    users:
        second:
        First:
    user: First
ghe.corp.example:
    users:
        me:
    user: me
`), 0o644)
	t.Setenv("GH_CONFIG_DIR", dir)
	us, act := ghUsers("github.com")
	if strings.Join(us, ",") != "second,First" || act != "First" {
		t.Errorf("github.com: %v %s", us, act)
	}
	us, act = ghUsers("ghe.corp.example")
	if strings.Join(us, ",") != "me" || act != "me" {
		t.Errorf("ghe: %v %s", us, act)
	}
	if hs := ghHosts(); strings.Join(hs, ",") != "github.com,ghe.corp.example" {
		t.Errorf("hosts: %v", hs)
	}
}

func TestSecretKey(t *testing.T) {
	k := secretKey(remote{Kind: "github", Host: "github.com"}, "Shubham076")
	if k != "tok.github.github.com.shubham076" {
		t.Errorf("key %q", k)
	}
	long := secretKey(remote{Kind: "gitlab", Host: strings.Repeat("h", 80)}, "x")
	if len(long) > 64 {
		t.Errorf("long key %d", len(long))
	}
}

func TestCleanLog(t *testing.T) {
	in := "2026-12-22T06:03:34.1234567Z \x1b[31mFAIL\x1b[0m\r\nprogress 10%\rprogress 100%\n\n"
	got := cleanLog(in)
	if len(got) != 2 || got[0] != "FAIL" || got[1] != "progress 100%" {
		t.Errorf("%q", got)
	}
}

func TestClipUTF8(t *testing.T) {
	s := strings.Repeat("é", 150) // 300 bytes
	c := clipUTF8(s, 200)
	if len(c) > 200 || !strings.HasPrefix(s, c) || len(c)%2 != 0 {
		t.Errorf("clip %d", len(c))
	}
}
