package config

import (
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// notReadByConfig are documented variables that the app does not read through FromEnv.
var notReadByConfig = map[string]bool{
	"TZ": true, // Go's time package reads it
}

// TestReadmeDocumentsTheEnvironmentVariables checks that the environment variable table in
// README.md has the same variables as FromEnv, and the defaults of the Docker image:
// the Dockerfile's ENV value if there is one, or else the default in the code.
func TestReadmeDocumentsTheEnvironmentVariables(t *testing.T) {
	dockerEnv := readDockerfileEnv(t, "../../Dockerfile")
	readme := readReadmeEnv(t, "../../README.md")

	read := map[string]bool{}
	want, err := FromEnv(func(key string) string {
		read[key] = true
		return dockerEnv[key]
	})
	if err != nil {
		t.Fatalf("the Dockerfile's ENV values are invalid: %v", err)
	}

	var documented []string
	for name := range readme {
		if !notReadByConfig[name] {
			documented = append(documented, name)
		}
	}
	slices.Sort(documented)
	if got := slices.Sorted(maps.Keys(read)); !slices.Equal(documented, got) {
		t.Errorf("variables\nin README.md:   %v\nread by config: %v", documented, got)
	}
	for name := range dockerEnv {
		if !read[name] {
			t.Errorf("the Dockerfile sets %s, but the config does not read it", name)
		}
	}

	for name, def := range readme {
		if def == "" || notReadByConfig[name] {
			continue
		}
		env := maps.Clone(dockerEnv)
		env[name] = def
		got, err := FromEnv(func(key string) string { return env[key] })
		if err != nil {
			t.Errorf("README.md: the default of %s is %q, which is invalid: %v", name, def, err)
		} else if !reflect.DeepEqual(got, want) {
			t.Errorf("README.md: the default of %s is %q, but it is not the default\nwith it: %+v\ndefault: %+v", name, def, *got, *want)
		}
	}
}

var dockerEnvLine = regexp.MustCompile(`^ENV ([A-Z0-9_]+)=(\S*)$`)

// readDockerfileEnv reads the ENV lines of the Dockerfile. Each ENV line must set one variable.
func readDockerfileEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "ENV ") {
			continue
		}
		m := dockerEnvLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("%s: use one variable for each ENV line, as in ENV NAME=value: %q", path, line)
		}
		env[m[1]] = m[2]
	}
	return env
}

var (
	readmeEnvRow   = regexp.MustCompile("^\\| `([A-Z0-9_]+)` \\| ([^|]*) \\|")
	firstBackticks = regexp.MustCompile("`([^`]*)`")
)

// readReadmeEnv reads the environment variable table of README.md. The default is the first
// value in backticks in the "Default" column, or "" if there is none, e.g. "(empty)".
func readReadmeEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for line := range strings.Lines(string(data)) {
		m := readmeEnvRow.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		def := ""
		if d := firstBackticks.FindStringSubmatch(m[2]); d != nil {
			def = d[1]
		}
		env[m[1]] = def
	}
	if len(env) == 0 {
		t.Fatalf("%s: the environment variable table was not found", path)
	}
	return env
}

var readmeKeyRow = regexp.MustCompile("^\\| `([a-z][A-Za-z0-9]*)` \\|")

// TestReadmeDocumentsThePageConfig checks that the tables of README.md have the same JSON keys
// as a page and a field of the page config.
func TestReadmeDocumentsThePageConfig(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	var documented []string
	for line := range strings.Lines(string(data)) {
		if m := readmeKeyRow.FindStringSubmatch(line); m != nil {
			documented = append(documented, m[1])
		}
	}
	slices.Sort(documented)

	var keys []string
	for _, typ := range []reflect.Type{reflect.TypeFor[Page](), reflect.TypeFor[Field]()} {
		for field := range typ.Fields() {
			keys = append(keys, field.Tag.Get("json"))
		}
	}
	slices.Sort(keys)

	if !slices.Equal(documented, keys) {
		t.Errorf("page config keys\nin README.md: %v\nin the code:  %v", documented, keys)
	}
}
