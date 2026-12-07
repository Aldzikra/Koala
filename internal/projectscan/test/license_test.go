package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestLicenseFacts(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"LICENSE": `MIT License

Copyright (c) 2024 Koala Team

Permission is hereby granted, free of charge, to any person obtaining a copy.
`,
	})

	want := projectscan.LicenseInfo{SPDX: "MIT", Year: "2024", Owner: "Koala Team"}
	if facts.License != want {
		t.Errorf("license = %+v, want %+v", facts.License, want)
	}
}

func TestMissingLicenseIsEmpty(t *testing.T) {
	facts := scanFiles(t, map[string]string{"README.md": "# Demo\n"})
	if facts.License != (projectscan.LicenseInfo{}) {
		t.Errorf("license = %+v, want zero", facts.License)
	}
}
