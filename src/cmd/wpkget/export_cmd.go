package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/deese/wpkget/src/internal/packages"
)

// runExport parses export-specific flags and delegates to handleExport.
func runExport(args []string) int {
	var (
		g   globals
		out string
	)
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	fs.Usage = usage
	registerGlobals(fs, &g)
	fs.StringVar(&out, "out", "", "write the list to this file instead of stdout")
	fs.StringVar(&out, "o", "", "shorthand for --out")
	parseInterspersed(fs, args)

	pkgList, err := packages.Load(pkgListFile(g.configPath))
	if err != nil {
		log.Fatalf("load package list: %v", err)
	}
	return handleExport(pkgList, out, os.Stdout, os.Stderr)
}

// handleExport writes the tracked packages as an install list file. Without
// out the list goes to stdout; with out the file must not exist yet. Settings
// the list format cannot express are reported on warnOut.
func handleExport(pkgList *packages.List, out string, stdout, warnOut io.Writer) int {
	if len(pkgList.Packages) == 0 {
		fmt.Fprintln(warnOut, "no packages tracked")
		return exitOK
	}

	list, warnings := exportList(pkgList.Packages)
	for _, w := range warnings {
		fmt.Fprintln(warnOut, "export: "+w)
	}

	if out == "" {
		fmt.Fprint(stdout, list)
		return exitOK
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		log.Printf("export: %v (an existing file is never overwritten)", err)
		return exitGeneral
	}
	if _, err := f.WriteString(list); err != nil {
		f.Close()
		log.Printf("export: write %s: %v", out, err)
		return exitGeneral
	}
	if err := f.Close(); err != nil {
		log.Printf("export: close %s: %v", out, err)
		return exitGeneral
	}
	return exitOK
}

// exportList renders entries in the syntax accepted by "install -r". Entries
// that cannot be represented are skipped with a warning; settings that the
// format cannot carry are dropped with a warning.
func exportList(entries []packages.Entry) (string, []string) {
	var (
		sb       strings.Builder
		warnings []string
	)
	sb.WriteString("# wpkget list, restore with: wpkget install -r <this file>\n")
	for _, e := range entries {
		line, warns := exportLine(e)
		warnings = append(warnings, warns...)
		if line != "" {
			sb.WriteString(line + "\n")
		}
	}
	return sb.String(), warnings
}

// exportLine renders one entry, or returns "" when it cannot be expressed.
func exportLine(e packages.Entry) (string, []string) {
	key := e.Key()
	var warnings []string

	for _, v := range []string{e.BinaryName, e.Match} {
		if strings.Contains(v, `"`) {
			return "", []string{fmt.Sprintf("%s skipped: a double quote in its options cannot be written to a list file", key)}
		}
	}

	// A self-hosted GitLab project can only be named by its URL, and URL
	// arguments do not accept an alias.
	arg := key
	provider := e.Provider
	if e.Host != "" {
		if e.Alias != "" {
			return "", []string{fmt.Sprintf("%s skipped: aliases cannot be combined with a self-hosted host (%s)", key, e.Host)}
		}
		arg = "https://" + e.Host + "/" + e.Repo
		provider = "" // implied by the URL
	}

	parts := []string{listQuote(arg)}
	if provider != "" && provider != "github" {
		parts = append(parts, "-p", provider)
	}
	if e.BinaryName != "" {
		parts = append(parts, "--name", listQuote(e.BinaryName))
	}
	if e.Match != "" {
		parts = append(parts, "--match", listQuote(e.Match))
	}
	if e.All {
		parts = append(parts, "--all")
	}

	var lost []string
	if e.BinDir != "" {
		lost = append(lost, "bin_dir")
	}
	if e.KeepVersion {
		lost = append(lost, "keep_version")
	}
	if e.PreferZip != nil {
		lost = append(lost, "prefer_zip")
	}
	if e.ExcludeFromAll != nil {
		lost = append(lost, "exclude_from_all")
	}
	if e.MinReleaseAge != "" {
		lost = append(lost, "min_release_age")
	}
	if len(lost) > 0 {
		warnings = append(warnings, fmt.Sprintf("%s: not representable in a list file, dropped: %s", key, strings.Join(lost, ", ")))
	}
	return strings.Join(parts, " "), warnings
}

// listQuote wraps s in double quotes when the list parser would otherwise
// split it or treat part of it as a comment.
func listQuote(s string) string {
	if strings.ContainsAny(s, " \t#") {
		return `"` + s + `"`
	}
	return s
}
