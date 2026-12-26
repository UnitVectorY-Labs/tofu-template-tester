package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
)

var (
	flagList        = flag.Bool("list-params", false, "List all template variables")
	flagIn          = flag.String("in", "", "Path to input template file (default: STDIN)")
	flagProps       = flag.String("properties", "", "Path to properties file (key=value)")
	flagInteractive = flag.Bool("interactive", false, "Prompt for missing variables interactively")
	flagOut         = flag.String("out", "", "Path to write output (default: STDOUT)")
)

// regex to find Terraform template placeholders like ${NAME} and escape sequences like $${ and %%{
var varRe = regexp.MustCompile(`\$\$\{|%%\{|\$\{\s*([A-Za-z0-9_]+)\s*\}`)
var semverRe = regexp.MustCompile(`^\d+\.\d+\.\d+`)

var Version = "dev" // This will be set by the build systems to the release version
const projectName = "tofu-template-tester"

func main() {
	// Set the build version from the build info if not set by the build system
	if Version == "dev" || Version == "" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			if bi.Main.Version != "" && bi.Main.Version != "(devel)" {
				Version = bi.Main.Version
			}
		}
	}

	showVersion := flag.Bool("version", false, "Print version")

	flag.Parse()

	if *showVersion {
		fmt.Printf("%s version %s\n", projectName, buildVersionOutput(Version))
		return
	}

	input, err := readInput(*flagIn)
	if err != nil {
		exitErr(err)
	}

	// List parameters
	if *flagList {
		names := listParams(input)
		for _, n := range names {
			fmt.Println(n)
		}
		return
	}

	// Load properties
	props := make(map[string]string)
	if *flagProps != "" {
		props, err = loadProperties(*flagProps)
		if err != nil {
			exitErr(err)
		}
	}

	// Interactive prompts
	if *flagInteractive {
		props = promptForVars(listParams(input), props)
	}

	// Process template
	output, err := processTemplate(input, props)
	if err != nil {
		exitErr(err)
	}

	// Write output
	if err := writeOutput(output, *flagOut); err != nil {
		exitErr(err)
	}
}

func readInput(path string) (string, error) {
	var reader io.Reader
	if path == "" {
		reader = os.Stdin
	} else {
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		reader = f
	}
	b, err := io.ReadAll(reader)
	return string(b), err
}

func listParams(template string) []string {
	matches := varRe.FindAllStringSubmatch(template, -1)
	set := make(map[string]struct{})
	for _, m := range matches {
		if m[1] != "" { // skip escape sequences ($${, %%{)
			set[m[1]] = struct{}{}
		}
	}
	vars := make([]string, 0, len(set))
	for k := range set {
		vars = append(vars, k)
	}
	sort.Strings(vars)
	return vars
}

func loadProperties(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	props := make(map[string]string)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			return nil, errors.New("invalid property line: " + line)
		}
		props[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	return props, scanner.Err()
}

func promptForVars(vars []string, existing map[string]string) map[string]string {
	s := bufio.NewScanner(os.Stdin)
	for _, v := range vars {
		if _, ok := existing[v]; !ok {
			fmt.Printf("%s: ", v)
			if !s.Scan() {
				exitErr(errors.New("input aborted"))
			}
			existing[v] = s.Text()
		}
	}
	return existing
}

func processTemplate(tmpl string, props map[string]string) (string, error) {
	var missingErr error
	result := varRe.ReplaceAllStringFunc(tmpl, func(match string) string {
		if missingErr != nil {
			return match
		}
		if match == "$${" {
			return "${"
		}
		if match == "%%{" {
			return "%{"
		}
		key := varRe.FindStringSubmatch(match)[1]
		val, ok := props[key]
		if !ok {
			missingErr = fmt.Errorf("missing property: %s", key)
			return match
		}
		return val
	})
	if missingErr != nil {
		return "", missingErr
	}
	return result, nil
}

func writeOutput(output, path string) error {
	var writer io.Writer
	if path == "" {
		writer = os.Stdout
	} else {
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		defer f.Close()
		writer = f
	}
	_, err := writer.Write([]byte(output))
	return err
}

func exitErr(err error) {
	fmt.Fprintln(os.Stderr, "Error:", err)
	os.Exit(1)
}

func buildVersionOutput(version string) string {
	normalized := version
	if semverRe.MatchString(normalized) && !strings.HasPrefix(normalized, "v") {
		normalized = "v" + normalized
	}
	return fmt.Sprintf("%s (%s, %s/%s)", normalized, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}
