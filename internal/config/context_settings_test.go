package config

import "testing"

func TestMaxOutputTokensAndCachePolicy(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MAX_OUTPUT_TOKENS", "")
	t.Setenv("DISABLE_PROMPT_CACHING", "")
	t.Setenv("ONLYBASH_DISABLE_PROMPT_CACHING", "")
	t.Setenv("ONLYBASH_PROMPT_CACHE_TTL", "")
	if n := MaxOutputTokens(); n != DefaultMaxOutputTokens {
		t.Fatalf("default %d", n)
	}
	if err := SetSetting("maxOutputTokens", "32000"); err != nil {
		t.Fatal(err)
	}
	if n := MaxOutputTokens(); n != 32000 {
		t.Fatalf("setting %d", n)
	}
	t.Setenv("ONLYBASH_MAX_OUTPUT_TOKENS", "64k")
	if n := MaxOutputTokens(); n != 64000 {
		t.Fatalf("env %d", n)
	}

	if off, ttl := PromptCachePolicy(); off || ttl != "" {
		t.Fatalf("default policy %v %q", off, ttl)
	}
	if err := SetSetting("promptCacheTTL", "1h"); err != nil {
		t.Fatal(err)
	}
	if _, ttl := PromptCachePolicy(); ttl != "1h" {
		t.Fatalf("ttl %q", ttl)
	}
	t.Setenv("DISABLE_PROMPT_CACHING", "1")
	if off, _ := PromptCachePolicy(); !off {
		t.Fatal("DISABLE_PROMPT_CACHING ignored")
	}
	if by := CacheOffBy(); by != "DISABLE_PROMPT_CACHING" { // the start names it
		t.Fatalf("turned off by %q", by)
	}
}
