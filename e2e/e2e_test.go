//go:build e2e

package e2e_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cucumber/godog"
)

func TestMain(m *testing.M) {
	var binDir string
	if os.Getenv("FOTOREFILE_BIN") == "" {
		bin, dir, err := buildBinary()
		if err != nil {
			fmt.Fprintf(os.Stderr, "build fotorefile: %v\n", err)
			os.Exit(1)
		}
		binDir = dir
		_ = os.Setenv("FOTOREFILE_BIN", bin)
	} else {
		fmt.Fprintf(os.Stderr, "using FOTOREFILE_BIN=%s (not rebuilt)\n", os.Getenv("FOTOREFILE_BIN"))
	}
	code := m.Run()
	if binDir != "" {
		_ = os.RemoveAll(binDir)
	}
	os.Exit(code)
}

func TestFeatures(t *testing.T) {
	bin := os.Getenv("FOTOREFILE_BIN")
	if bin == "" {
		t.Fatal("FOTOREFILE_BIN is not set")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("fotorefile binary %q: %v", bin, err)
	}

	opts := &godog.Options{
		Format:   "pretty",
		Paths:    []string{"features"},
		TestingT: t,
		Strict:   true,
		Tags:     os.Getenv("GODOG_TAGS"),
	}
	suite := godog.TestSuite{
		Name:                "fotorefile",
		Options:             opts,
		ScenarioInitializer: initializeScenario,
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}

func buildBinary() (bin string, dir string, err error) {
	dir, err = os.MkdirTemp("", "fotorefile-e2e-bin-*")
	if err != nil {
		return "", "", err
	}
	bin = filepath.Join(dir, "fotorefile")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/fotorefile")
	cmd.Dir = moduleRoot()
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		_ = os.RemoveAll(dir)
		return "", "", err
	}
	return bin, dir, nil
}

func moduleRoot() string {
	if root := os.Getenv("FOTOREFILE_MODULE_ROOT"); root != "" {
		return root
	}
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		if _, err := os.Stat(filepath.Join(dir, "testdata", "media")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			// No go.mod or testdata/media found; last resort for odd layouts.
			return filepath.Clean(filepath.Join(wd, ".."))
		}
		dir = parent
	}
}
