package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestRustManifestFacts(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"Cargo.toml": `[package]
name = "demo-rust"
description = "A rust demo"
edition = "2021"

[dependencies]
axum = "0.7"
tokio = { version = "1.35", features = ["full"] }
`,
		"src/main.rs": "fn main() {}\n",
	})

	if facts.Name != "demo-rust" {
		t.Errorf("name = %q, want demo-rust", facts.Name)
	}
	if facts.Description != "A rust demo" {
		t.Errorf("description = %q", facts.Description)
	}
	if !contains(facts.Languages, projectscan.LangVersion{Language: "rust", Version: "2021"}) {
		t.Errorf("languages = %+v, want rust 2021", facts.Languages)
	}
	if !contains(facts.Frameworks, projectscan.Dependency{Name: "axum", Version: "0.7"}) {
		t.Errorf("frameworks = %+v, want axum 0.7", facts.Frameworks)
	}
	if !contains(facts.Frameworks, projectscan.Dependency{Name: "tokio", Version: "1.35"}) {
		t.Errorf("frameworks = %+v, want inline tokio version", facts.Frameworks)
	}
	if !contains(facts.Entrypoints, "src/main.rs") {
		t.Errorf("entrypoints = %+v, want src/main.rs", facts.Entrypoints)
	}
}
