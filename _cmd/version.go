// version.go propagates the desktop app's version from _cmd/kue/version
// (the single source of truth) to build/config.yml and frontend/package.json.
// Run it from the repository root:
//
//	go run _cmd/version.go          # re-sync the other files to the version file
//	go run _cmd/version.go 1.2.3    # set a specific version everywhere
//	go run _cmd/version.go -bump    # choose patch/minor/major interactively
//	go run _cmd/version.go -print   # print the current version only
//
// The platform build assets (build/windows/info.json etc.) are regenerated
// from config.yml by `wails3 update build-assets`, not by this script; see
// the local:deploy task described in _cmd/kue/AGENTS.md.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const (
	versionFile = "./_cmd/kue/version"
	configYml   = "./_cmd/kue/build/config.yml"
	packJsn     = "./_cmd/kue/frontend/package.json"
)

// Only the value is replaced; indentation and trailing comments are kept.
// The line must start with whitespace only, so the commented-out
// `#   version: "0.0.1"` example in config.yml's ios section never matches.
var (
	configRg = regexp.MustCompile(`^(\s*version:\s*")[0-9]+\.[0-9]+\.[0-9]+(".*)$`)
	packRg   = regexp.MustCompile(`^(\s*"version":\s*")[0-9]+\.[0-9]+\.[0-9]+(".*)$`)
)

const inquiry = `
Now Version: %s

  Enter   -> Patch Version
  1:Patch -> %s
  2:Minor -> %s
  3:Major -> %s
  Other   -> Cancel

Please select the upgrade version(1-3)[1]:`

type ver struct {
	major int
	minor int
	patch int
}

func parseVer(v string) *ver {
	rtn := ver{-1, -1, -1}
	vals := strings.Split(v, ".")
	if len(vals) == 3 {
		rtn.major = parseInt(vals[0])
		rtn.minor = parseInt(vals[1])
		rtn.patch = parseInt(vals[2])
	}
	return &rtn
}

func parseInt(v string) int {
	val, err := strconv.Atoi(v)
	if err != nil || val < 0 {
		return -1
	}
	return val
}

func (v ver) addMajor() *ver { return &ver{v.major + 1, 0, 0} }
func (v ver) addMinor() *ver { return &ver{v.major, v.minor + 1, 0} }
func (v ver) addPatch() *ver { return &ver{v.major, v.minor, v.patch + 1} }
func (v ver) String() string { return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch) }
func (v *ver) isError() bool {
	return v == nil || v.major < 0 || v.minor < 0 || v.patch < 0
}

var (
	bump     bool
	printVer bool
)

func main() {
	flag.BoolVar(&bump, "bump", false, "choose the new version interactively")
	flag.BoolVar(&printVer, "print", false, "print the current version")
	flag.Parse()

	// -print: only report the current value, without touching other files.
	if printVer {
		v, err := parseVersion()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %+v\n", err)
			os.Exit(1)
		}
		fmt.Println(v)
		return
	}

	if err := run(flag.Args()); err != nil {
		fmt.Fprintf(os.Stderr, "run() error: %+v\n", err)
		os.Exit(1)
	}
	fmt.Println("Success")
}

func run(args []string) error {
	now, err := parseVersion()
	if err != nil {
		return err
	}

	// No arguments or flags: re-sync the other files to the current value.
	if len(args) == 0 && !bump {
		fmt.Println("Version:", now)
		return write(now)
	}

	var rtn *ver
	if bump {
		rtn = inquiryVersion(now)
	} else {
		rtn = parseVer(args[0])
	}
	if rtn.isError() {
		return fmt.Errorf("input version error")
	}

	fmt.Println("Version:", rtn)

	// Rewrite the other files first and the version file (the source of
	// truth) last, so a failure never leaves the files disagreeing.
	if err := write(rtn); err != nil {
		return err
	}
	if err := os.WriteFile(versionFile, []byte(rtn.String()+"\n"), 0644); err != nil {
		return err
	}
	fmt.Println("Write:", versionFile)
	return nil
}

func inquiryVersion(now *ver) *ver {
	major := now.addMajor()
	minor := now.addMinor()
	patch := now.addPatch()
	fmt.Fprintf(os.Stdout, inquiry, now, patch, minor, major)
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Scan()
	switch strings.TrimSpace(scanner.Text()) {
	case "", "1":
		return patch
	case "2":
		return minor
	case "3":
		return major
	}
	return &ver{-1, -1, -1}
}

func parseVersion() (*ver, error) {
	data, err := os.ReadFile(versionFile)
	if err != nil {
		return nil, err
	}
	v := parseVer(strings.TrimSpace(string(data)))
	if v.isError() {
		return nil, fmt.Errorf("invalid version in %s: %q", versionFile, strings.TrimSpace(string(data)))
	}
	return v, nil
}

type op struct {
	path string
	rg   *regexp.Regexp
}

func write(v *ver) error {
	ops := []op{
		{configYml, configRg},
		{packJsn, packRg},
	}

	// Prepare every replacement before writing any, so a failure leaves no
	// file half-updated.
	outs := make([][]byte, len(ops))
	for i, o := range ops {
		out, err := replaceVersion(o, v)
		if err != nil {
			return err
		}
		outs[i] = out
	}
	for i, o := range ops {
		if err := os.WriteFile(o.path, outs[i], 0644); err != nil {
			return err
		}
		fmt.Println("Write:", o.path)
	}
	return nil
}

// replaceVersion replaces only the first matching line, keeping the file's
// line endings (CRLF/LF) as they are.
func replaceVersion(o op, v *ver) ([]byte, error) {
	data, err := os.ReadFile(o.path)
	if err != nil {
		return nil, err
	}
	lines := strings.SplitAfter(string(data), "\n")
	for i, line := range lines {
		body := strings.TrimRight(line, "\r\n")
		if !o.rg.MatchString(body) {
			continue
		}
		eol := line[len(body):]
		lines[i] = o.rg.ReplaceAllString(body, "${1}"+v.String()+"${2}") + eol
		return []byte(strings.Join(lines, "")), nil
	}
	return nil, fmt.Errorf("version line not found: %s", o.path)
}
