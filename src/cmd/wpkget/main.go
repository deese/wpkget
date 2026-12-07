package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/deese/wpkget/src/internal/agilebits"
	"github.com/deese/wpkget/src/internal/asset"
	"github.com/deese/wpkget/src/internal/config"
	"github.com/deese/wpkget/src/internal/github"
	"github.com/deese/wpkget/src/internal/gitlab"
	"github.com/deese/wpkget/src/internal/herdr"
	"github.com/deese/wpkget/src/internal/install"
	"github.com/deese/wpkget/src/internal/packages"
	"github.com/deese/wpkget/src/internal/progress"
	"github.com/deese/wpkget/src/internal/sysinternals"
	"github.com/deese/wpkget/src/internal/ui"
	"github.com/deese/wpkget/src/internal/zipdown"
)

// version is overridden at build time via -ldflags "-X main.version=vX.Y".
var version = "dev"

// Exit codes.
const (
	exitOK      = 0
	exitGeneral = 1
	exitNoAsset = 2
	exitNetwork = 3
)

// globals holds flag values that apply to every subcommand.
type globals struct {
	configPath string
	binDir     string
	userAgent  string
	dryRun     bool
	verbose    bool
	debug      bool
	debugHTTP  bool
	progress   string
	modern     optBool
	quiet      bool
	minAge     string // --min-age as typed; parsed by setup into minAgeValue
	// minAgeSet reports that --min-age was given, even as 0, which disables the
	// minimum for this run.
	minAgeSet   bool
	minAgeValue time.Duration
}

// trackedLookup returns the options to resolve the release a tracked package
// would be updated to. Current is the installed tag, so that an installed
// release newer than the minimum age allows is kept rather than downgraded.
func trackedLookup(cfg *config.Config, g *globals, e *packages.Entry) install.Options {
	return install.Options{
		Repo:      e.Repo,
		Alias:     e.Alias,
		Provider:  e.Provider,
		Host:      e.Host,
		Match:     e.Match,
		UserAgent: cfg.UserAgent,
		Verbose:   g.verbose,
		DebugHTTP: g.debugHTTP,
		MinAge:    effectiveMinAge(cfg, g, e),
		PreferZip: effectivePreferZip(cfg, e),
		Current:   e.Version,
	}
}

// effectivePreferZip returns whether to prefer .zip assets: the package's own
// setting when it has one, otherwise the global prefer_zip.
func effectivePreferZip(cfg *config.Config, entry *packages.Entry) bool {
	if entry != nil && entry.PreferZip != nil {
		return *entry.PreferZip
	}
	return cfg.PreferZip
}

// effectiveExclude returns the exclude_from_all patterns to apply: the
// package's own list when it has one, otherwise the global one.
func effectiveExclude(cfg *config.Config, entry *packages.Entry) []string {
	if entry != nil && entry.ExcludeFromAll != nil {
		return *entry.ExcludeFromAll
	}
	return cfg.ExcludeFromAll
}

// effectiveMinAge returns the minimum release age to apply: --min-age first,
// then the package's own setting, then the global one. Values were validated
// when the config and package list were loaded.
func effectiveMinAge(cfg *config.Config, g *globals, entry *packages.Entry) time.Duration {
	if g.minAgeSet {
		return g.minAgeValue
	}
	if entry != nil && entry.MinReleaseAge != "" {
		d, _ := config.ParseMinAge(entry.MinReleaseAge)
		return d
	}
	d, _ := config.ParseMinAge(cfg.MinReleaseAge)
	return d
}

// registerGlobals binds global flags to g on the given FlagSet.
func registerGlobals(fs *flag.FlagSet, g *globals) {
	fs.StringVar(&g.configPath, "config", "", "path to config file (overrides WPKGET_CONFIG and default)")
	fs.StringVar(&g.binDir, "bin-dir", "", "destination directory (overrides config)")
	fs.StringVar(&g.userAgent, "user-agent", "", "User-Agent header for HTTP requests (overrides config)")
	fs.BoolVar(&g.dryRun, "dry-run", false, "print what would be done without doing it")
	fs.BoolVar(&g.verbose, "verbose", false, "enable verbose output")
	fs.BoolVar(&g.debug, "debug", false, "print step-by-step diagnostic output")
	fs.BoolVar(&g.debugHTTP, "debug-http", false, "dump outgoing HTTP requests and response bodies")
	fs.StringVar(&g.progress, "progress", "", "download progress bar: auto (default), always or never")
	fs.Var(&g.modern, "modern", "modern terminal output: colors, aligned columns, live progress (overrides modern_term)")
	fs.BoolFunc("no-modern", "classic terminal output (overrides modern_term)", func(string) error { g.modern = optBool{set: true}; return nil })
	fs.BoolVar(&g.quiet, "quiet", false, "modern output: hide up-to-date and pinned packages")
	fs.BoolVar(&g.quiet, "q", false, "shorthand for --quiet")
	fs.StringVar(&g.minAge, "min-age", "", "only use releases published at least this long ago, e.g. 48h; 0 disables (overrides config)")
}

// parseInterspersed calls fs.Parse repeatedly, collecting positional arguments
// that appear between flags. This allows flags and positionals in any order.
func parseInterspersed(fs *flag.FlagSet, args []string) []string {
	var positionals []string
	for len(args) > 0 {
		_ = fs.Parse(args) // stops at first non-flag token
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		positionals = append(positionals, rest[0])
		args = rest[1:]
	}
	return positionals
}

// setup loads config, the package list, and the zipdown client from g.
func setup(g *globals) (*config.Config, *packages.List, *zipdown.Client) {
	cfg, err := config.Load(g.configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if g.binDir != "" {
		cfg.BinDir = g.binDir
	}
	if g.userAgent != "" {
		cfg.UserAgent = g.userAgent
	}
	if g.progress != "" {
		if !progress.ValidMode(g.progress) {
			log.Fatalf("invalid --progress %q (want auto, always or never)", g.progress)
		}
		cfg.Progress = g.progress
	}
	if g.minAge != "" {
		d, err := config.ParseMinAge(g.minAge)
		if err != nil {
			log.Fatalf("--min-age: %v", err)
		}
		g.minAgeSet, g.minAgeValue = true, d
	}
	github.Configure(cfg)
	gitlab.Configure(cfg)
	zd := zipdown.New(cfg.ZipdownURL, cfg.ZipdownToken, cfg.UserAgent)
	zd.SetDebugHTTP(g.debugHTTP)
	pkgList, err := packages.Load(pkgListFile(g.configPath))
	if err != nil {
		log.Fatalf("load package list: %v", err)
	}
	return cfg, pkgList, zd
}

// progressOut returns where to draw the download progress bar, or nil when it
// is disabled. In auto mode it stays off while verbose/debug output is
// enabled, because those logs share stderr with the bar.
func progressOut(cfg *config.Config, g *globals) io.Writer {
	if cfg.Progress == progress.Auto && (g.verbose || g.debug || g.debugHTTP) {
		return nil
	}
	if progress.Enabled(cfg.Progress, os.Stderr) {
		return os.Stderr
	}
	return nil
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("wpkget: ")

	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		os.Exit(exitGeneral)
	}
	if args[0] == "--version" || args[0] == "-version" {
		fmt.Println(version)
		os.Exit(exitOK)
	}

	// Detect the subcommand: parse a scratch FlagSet (global flags only) to
	// skip any global flags that precede the subcommand token.
	scratch := flag.NewFlagSet("", flag.ContinueOnError)
	scratch.SetOutput(io.Discard)
	var scratchG globals
	registerGlobals(scratch, &scratchG)
	scratch.Parse(args) // stops at first positional (the subcommand)

	if scratch.NArg() == 0 {
		log.Print("no subcommand given")
		usage()
		os.Exit(exitGeneral)
	}

	subcmd := scratch.Arg(0)

	// Reconstruct the arg list without the subcommand token.
	// Flags that appeared before the subcommand are preserved so the
	// per-subcommand FlagSet can re-parse them together with everything else.
	nFlagsBeforeSubcmd := len(args) - scratch.NArg()
	rest := append(
		args[:nFlagsBeforeSubcmd:nFlagsBeforeSubcmd],
		scratch.Args()[1:]...,
	)

	switch subcmd {
	case "install":
		os.Exit(runInstall(rest))
	case "update":
		os.Exit(runUpdate(rest))
	case "check":
		os.Exit(runCheck(rest))
	case "list":
		os.Exit(runList(rest))
	case "remove":
		os.Exit(runRemove(rest))
	case "export":
		os.Exit(runExport(rest))
	case "url":
		os.Exit(runURL(rest))
	case "get":
		os.Exit(runGet(rest))
	case "config":
		os.Exit(runConfig(rest))
	case "show":
		os.Exit(runShow(rest))
	case "version", "--version", "-version":
		fmt.Println(version)
		os.Exit(exitOK)
	default:
		log.Printf("unknown command %q", subcmd)
		usage()
		os.Exit(exitGeneral)
	}
}

// runInstall parses install-specific flags and delegates to handleInstall.
func runInstall(args []string) int {
	var (
		g          globals
		binaryName string
		match      string
		all        bool
		provider   string
		listFile   string
	)
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	fs.Usage = usage
	registerGlobals(fs, &g)
	fs.StringVar(&binaryName, "name", "", "rename the installed binary (single repo only)")
	fs.StringVar(&match, "match", "", "glob pattern to select the release asset")
	fs.BoolVar(&all, "all", false, "copy all archive contents to bin-dir")
	fs.StringVar(&provider, "provider", "", "source provider: github (default), gitlab, sysinternals, agilebits or herdr")
	fs.StringVar(&provider, "p", "", "shorthand for --provider")
	fs.StringVar(&listFile, "file", "", "install the packages listed in this file (one per line)")
	fs.StringVar(&listFile, "r", "", "shorthand for --file")

	repos := parseInterspersed(fs, args)
	var items []installItem
	for _, arg := range repos {
		items = append(items, installItem{arg: arg, provider: provider, binaryName: binaryName, match: match, all: all})
	}
	if listFile != "" {
		fromFile, err := loadInstallList(listFile, provider)
		if err != nil {
			log.Printf("install: read %s: %v", listFile, err)
			return exitGeneral
		}
		items = append(items, fromFile...)
	}
	cfg, pkgList, zd := setup(&g)
	return handleInstall(items, binaryName, g.binDir, cfg, pkgList, zd, &g)
}

// runUpdate parses global flags and delegates to handleUpdate.
func runUpdate(args []string) int {
	var g globals
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	fs.Usage = usage
	registerGlobals(fs, &g)
	repos := parseInterspersed(fs, args)
	cfg, pkgList, zd := setup(&g)
	return handleUpdate(repos, cfg, pkgList, zd, &g)
}

// runCheck parses global flags and delegates to handleCheck.
func runCheck(args []string) int {
	var g globals
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	fs.Usage = usage
	registerGlobals(fs, &g)
	parseInterspersed(fs, args)
	cfg, pkgList, _ := setup(&g)
	return handleCheck(pkgList, cfg, &g)
}

// runList parses the -v flag plus globals and delegates to handleList.
func runList(args []string) int {
	var (
		g       globals
		showURL bool
	)
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	fs.Usage = usage
	registerGlobals(fs, &g)
	fs.BoolVar(&showURL, "v", false, "include resolved download URL")
	parseInterspersed(fs, args)
	cfg, pkgList, _ := setup(&g)
	return handleList(showURL, pkgList, cfg, &g)
}

// runRemove parses global flags and delegates to handleRemove.
func runRemove(args []string) int {
	var g globals
	fs := flag.NewFlagSet("remove", flag.ExitOnError)
	fs.Usage = usage
	registerGlobals(fs, &g)
	repos := parseInterspersed(fs, args)
	_, pkgList, _ := setup(&g)
	return handleRemove(repos, pkgList)
}

// runURL parses global flags and delegates to handleURL.
func runURL(args []string) int {
	var (
		g        globals
		provider string
	)
	fs := flag.NewFlagSet("url", flag.ExitOnError)
	fs.Usage = usage
	registerGlobals(fs, &g)
	fs.StringVar(&provider, "provider", "", "source provider: github (default), gitlab, sysinternals, agilebits or herdr")
	fs.StringVar(&provider, "p", "", "shorthand for --provider")
	repos := parseInterspersed(fs, args)
	cfg, _, _ := setup(&g)
	return handleURL(repos, provider, cfg, &g)
}

// runShow parses global flags and delegates to handleShow.
func runShow(args []string) int {
	var (
		g        globals
		provider string
	)
	fs := flag.NewFlagSet("show", flag.ExitOnError)
	fs.Usage = usage
	registerGlobals(fs, &g)
	fs.StringVar(&provider, "provider", "", "source provider: github (default), gitlab, sysinternals, agilebits or herdr")
	fs.StringVar(&provider, "p", "", "shorthand for --provider")
	repos := parseInterspersed(fs, args)
	cfg, pkgList, _ := setup(&g)
	return handleShow(repos, provider, pkgList, cfg, &g)
}

// handleInstall downloads and installs the latest release for each given repo.
// binaryName is the --name flag; it is only valid when a single package is given.
func handleInstall(items []installItem, binaryName, binDir string, cfg *config.Config, pkgList *packages.List, zd *zipdown.Client, g *globals) int {
	if len(items) == 0 {
		log.Print("install: missing <user/repo> argument")
		return exitGeneral
	}
	if binaryName != "" && len(items) > 1 {
		log.Print("install: --name can only be used with a single repo")
		return exitGeneral
	}

	effectiveBinDir := cfg.BinDir
	if binDir != "" {
		effectiveBinDir = binDir
	}

	var names []string
	for _, it := range items {
		if spec, err := parseRepoArg(it.arg, it.provider); err == nil {
			names = append(names, spec.key())
		}
	}
	u := newUI(cfg, g, names, nil) // nil selects the classic output
	if u != nil {
		u.Header(headerTitle, effectiveBinDir)
	}

	code := exitOK
	// fail reports an error as a row (modern output) or on stderr (classic).
	fail := func(repo string, err error, c int) {
		code = c
		if u != nil {
			u.Row(ui.Result{Repo: repo, Status: ui.Failed, Err: err})
			return
		}
		log.Printf("install %s: %v", repo, err)
	}

	for _, it := range items {
		rawArg, binaryName, match, all := it.arg, it.binaryName, it.match, it.all
		spec, err := parseRepoArg(rawArg, it.provider)
		if err != nil {
			fail(rawArg, err, exitGeneral)
			continue
		}
		if err := validateRepo(spec.repo); err != nil {
			fail(rawArg, err, exitGeneral)
			continue
		}

		opts := install.Options{
			Repo:           spec.repo,
			Alias:          spec.alias,
			Provider:       spec.provider,
			Host:           spec.host,
			BinDir:         effectiveBinDir,
			BinaryName:     binaryName,
			Match:          match,
			All:            all,
			ExcludeFromAll: effectiveExclude(cfg, pkgList.Get(spec.repo, spec.alias)),
			DryRun:         g.dryRun,
			Verbose:        g.verbose,
			Debug:          g.debug,
			DebugHTTP:      g.debugHTTP,
			UserAgent:      cfg.UserAgent,
			Progress:       progressOut(cfg, g),
			Zipdown:        zd,
			MinAge:         effectiveMinAge(cfg, g, pkgList.Get(spec.repo, spec.alias)),
			PreferZip:      effectivePreferZip(cfg, pkgList.Get(spec.repo, spec.alias)),
		}
		if u != nil {
			opts.Feedback = u
		}
		result, err := install.Run(opts)
		if err != nil {
			fail(spec.key(), err, mapError(err))
			continue
		}

		if g.dryRun {
			if u != nil {
				u.Row(ui.Result{Repo: spec.key(), New: result.Version, Status: ui.Updated, DryRun: true})
			}
			continue
		}

		pkgList.Upsert(spec.repo, spec.alias, spec.provider, spec.host, result.Version, binaryName, binDir, match, all)
		if err := pkgList.Save(); err != nil {
			log.Printf("install %s: save package list: %v", spec.key(), err)
			code = exitGeneral
			continue
		}
		if u != nil {
			u.Row(ui.Result{Repo: spec.key(), New: result.Version, Status: ui.Updated, Size: result.Size, Dur: result.Duration})
			continue
		}
		fmt.Printf("installed %s %s → %s\n", spec.key(), result.Version, result.BinaryPath)
	}

	if u != nil {
		u.Summary()
	}
	return code
}

// handleUpdate checks all tracked packages for new releases and installs them.
// When repos is non-empty only those tracked packages are considered.
func handleUpdate(repos []string, cfg *config.Config, pkgList *packages.List, zd *zipdown.Client, g *globals) int {
	if len(pkgList.Packages) == 0 {
		fmt.Println("no packages tracked")
		return exitOK
	}

	code := exitOK
	targets := pkgList.Packages
	if len(repos) > 0 {
		targets = nil
		for _, arg := range repos {
			entry, err := findTracked(pkgList, arg)
			if err != nil {
				log.Printf("update %s: %v", arg, err)
				code = exitGeneral
				continue
			}
			targets = append(targets, *entry)
		}
	}

	var names, versions []string
	for _, e := range targets {
		names = append(names, e.Key())
		versions = append(versions, e.Version)
	}
	u := newUI(cfg, g, names, versions) // nil selects the classic output
	if u != nil {
		u.Header(headerTitle, cfg.BinDir)
	}

	// fail reports an error as a row (modern output) or on stderr (classic).
	fail := func(entry packages.Entry, err error) {
		code = mapError(err)
		if u != nil {
			u.Row(ui.Result{Repo: entry.Key(), Old: entry.Version, Status: ui.Failed, Err: err})
			return
		}
		log.Printf("update %s: %v", entry.Key(), err)
	}

	for _, entry := range targets {
		if entry.KeepVersion {
			if u != nil {
				u.Row(ui.Result{Repo: entry.Key(), New: entry.Version, Status: ui.Pinned})
			} else {
				fmt.Printf("%s is pinned, skipping\n", entry.Key())
			}
			continue
		}
		lookup := trackedLookup(cfg, g, &entry)
		latest, _, err := install.ResolveURL(lookup)
		if err != nil {
			fail(entry, err)
			continue
		}

		if latest == entry.Version {
			if u != nil {
				u.Row(ui.Result{Repo: entry.Key(), New: entry.Version, Status: ui.UpToDate})
			} else {
				fmt.Printf("%s is up to date (%s)\n", entry.Key(), entry.Version)
			}
			continue
		}

		// Never downgrade: a stale proxy or mirror can resolve to an older tag.
		if isOlderVersion(latest, entry.Version) {
			warning := fmt.Sprintf("%s: resolved %s is older than the installed %s, keeping it (stale proxy or mirror?)", entry.Key(), latest, entry.Version)
			if u != nil {
				u.Row(ui.Result{Repo: entry.Key(), New: entry.Version, Status: ui.UpToDate})
				u.Note(warning)
			} else {
				log.Printf("update %s", warning)
			}
			continue
		}

		if g.dryRun {
			if u != nil {
				u.Row(ui.Result{Repo: entry.Key(), Old: entry.Version, New: latest, Status: ui.Updated, DryRun: true})
			} else {
				fmt.Printf("dry-run: would update %s %s → %s\n", entry.Key(), entry.Version, latest)
			}
			continue
		}

		effectiveBinDir := cfg.BinDir
		if entry.BinDir != "" {
			effectiveBinDir = entry.BinDir
		}

		opts := install.Options{
			Repo:           entry.Repo,
			Alias:          entry.Alias,
			Provider:       entry.Provider,
			Host:           entry.Host,
			BinDir:         effectiveBinDir,
			BinaryName:     entry.BinaryName,
			Match:          entry.Match,
			All:            entry.All,
			ExcludeFromAll: effectiveExclude(cfg, &entry),
			Verbose:        g.verbose,
			Debug:          g.debug,
			DebugHTTP:      g.debugHTTP,
			UserAgent:      cfg.UserAgent,
			Progress:       progressOut(cfg, g),
			Zipdown:        zd,
			MinAge:         lookup.MinAge,
			PreferZip:      lookup.PreferZip,
			Current:        lookup.Current,
		}
		if u != nil {
			opts.Feedback = u
		}
		result, err := install.Run(opts)
		if err != nil {
			fail(entry, err)
			continue
		}

		if u != nil {
			u.Row(ui.Result{Repo: entry.Key(), Old: entry.Version, New: result.Version, Status: ui.Updated, Size: result.Size, Dur: result.Duration})
		} else {
			fmt.Printf("updated %s %s → %s (%s)\n", entry.Key(), entry.Version, result.Version, result.BinaryPath)
		}
		pkgList.Upsert(entry.Repo, entry.Alias, entry.Provider, entry.Host, result.Version, entry.BinaryName, entry.BinDir, entry.Match, entry.All)
		// Save after each package so an interruption (e.g. Ctrl+C) keeps the progress made so far.
		if err := pkgList.Save(); err != nil {
			log.Printf("update %s: save package list: %v", entry.Key(), err)
			code = exitGeneral
		}
	}

	if u != nil {
		u.Summary()
	}
	return code
}

// findTracked returns the tracked entry for a repo argument. A plain
// "owner/repo" matches on the repo path alone; a URL must also match the host.
func findTracked(pkgList *packages.List, arg string) (*packages.Entry, error) {
	spec, err := parseRepoArg(arg, "")
	if err != nil {
		return nil, err
	}
	isURL := strings.HasPrefix(arg, "https://") || strings.HasPrefix(arg, "http://")
	for i := range pkgList.Packages {
		e := &pkgList.Packages[i]
		if e.Repo == spec.repo && e.Alias == spec.alias && (!isURL || e.Host == spec.host) {
			return e, nil
		}
	}
	return nil, fmt.Errorf("not tracked (use install to add it)")
}

// handleList prints all tracked packages.
func handleList(showURL bool, pkgList *packages.List, cfg *config.Config, g *globals) int {
	if len(pkgList.Packages) == 0 {
		fmt.Println("no packages tracked")
		return exitOK
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	if showURL {
		fmt.Fprintln(w, "REPO\tPROVIDER\tVERSION\tBINARY NAME\tBIN DIR\tURL")
	} else {
		fmt.Fprintln(w, "REPO\tPROVIDER\tVERSION\tBINARY NAME\tBIN DIR")
	}

	code := exitOK
	for _, e := range pkgList.Packages {
		provider := e.Provider
		if provider == "" {
			provider = "github" // empty provider means the default
		}
		if !showURL {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", e.Key(), provider, e.Version, e.BinaryName, e.BinDir)
			continue
		}
		_, url, err := install.ResolveURL(trackedLookup(cfg, g, &e))
		if err != nil {
			log.Printf("list %s: resolve url: %v", e.Key(), err)
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", e.Key(), provider, e.Version, e.BinaryName, e.BinDir, "(error)")
			code = mapError(err)
			continue
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", e.Key(), provider, e.Version, e.BinaryName, e.BinDir, url)
	}
	w.Flush()
	return code
}

// handleCheck queries the latest release for each tracked package without downloading.
func handleCheck(pkgList *packages.List, cfg *config.Config, g *globals) int {
	if len(pkgList.Packages) == 0 {
		fmt.Println("no packages tracked")
		return exitOK
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "REPO\tINSTALLED\tLATEST\tSTATUS")

	code := exitOK
	for _, e := range pkgList.Packages {
		if e.KeepVersion {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.Key(), e.Version, "-", "pinned")
			continue
		}
		latest, _, err := install.ResolveURL(trackedLookup(cfg, g, &e))
		if err != nil {
			log.Printf("check %s: %v", e.Key(), err)
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.Key(), e.Version, "(error)", "error")
			code = mapError(err)
			continue
		}
		status := "up to date"
		if latest != e.Version {
			status = "update available"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.Key(), e.Version, latest, status)
	}
	w.Flush()
	return code
}

// handleRemove removes repos from the tracking list.
func handleRemove(repos []string, pkgList *packages.List) int {
	if len(repos) == 0 {
		log.Print("remove: missing <user/repo> argument")
		return exitGeneral
	}

	code := exitOK
	for _, arg := range repos {
		repo, alias := splitAlias(arg)
		if !pkgList.Remove(repo, alias) {
			log.Printf("remove: %s is not tracked", arg)
			code = exitGeneral
			continue
		}
		fmt.Printf("removed %s from tracking\n", arg)
	}

	if err := pkgList.Save(); err != nil {
		log.Printf("remove: save package list: %v", err)
		return exitGeneral
	}
	return code
}

// handleURL resolves and prints the download URL without downloading.
func handleURL(repos []string, flagProvider string, cfg *config.Config, g *globals) int {
	if len(repos) == 0 {
		log.Print("url: missing <user/repo> argument")
		return exitGeneral
	}

	code := exitOK
	for _, rawArg := range repos {
		spec, err := parseRepoArg(rawArg, flagProvider)
		if err != nil {
			log.Printf("url %s: %v", rawArg, err)
			code = exitGeneral
			continue
		}
		if err := validateRepo(spec.repo); err != nil {
			log.Printf("url %s: %v", rawArg, err)
			code = exitGeneral
			continue
		}

		version, url, err := install.ResolveURL(install.Options{
			Repo:      spec.repo,
			Alias:     spec.alias,
			Provider:  spec.provider,
			Host:      spec.host,
			UserAgent: cfg.UserAgent,
			Verbose:   g.verbose,
			DebugHTTP: g.debugHTTP,
			MinAge:    effectiveMinAge(cfg, g, nil),
			PreferZip: effectivePreferZip(cfg, nil),
		})
		if err != nil {
			log.Printf("url %s: %v", spec.key(), err)
			code = mapError(err)
			continue
		}
		fmt.Printf("%s\t%s\t%s\n", spec.key(), version, url)
	}
	return code
}

// handleShow prints detailed information about a package and lists all available release assets.
func handleShow(repos []string, flagProvider string, pkgList *packages.List, cfg *config.Config, g *globals) int {
	if len(repos) == 0 {
		log.Print("show: missing <user/repo> argument")
		return exitGeneral
	}

	code := exitOK
	for i, rawArg := range repos {
		spec, err := parseRepoArg(rawArg, flagProvider)
		if err != nil {
			log.Printf("show %s: %v", rawArg, err)
			code = exitGeneral
			continue
		}
		if err := validateRepo(spec.repo); err != nil {
			log.Printf("show %s: %v", rawArg, err)
			code = exitGeneral
			continue
		}

		if i > 0 {
			fmt.Println()
		}

		var release *github.Release
		switch spec.provider {
		case "gitlab":
			release, err = gitlab.LatestRelease(spec.host, spec.repo, cfg.UserAgent, g.debugHTTP)
		case sysinternals.Provider:
			release, err = sysinternals.LatestRelease(spec.repo, cfg.UserAgent, g.debugHTTP)
		case agilebits.Provider:
			release, err = agilebits.LatestRelease(spec.repo, cfg.UserAgent, g.debugHTTP)
		case herdr.Provider:
			release, err = herdr.LatestRelease(spec.repo, cfg.UserAgent, g.debugHTTP)
		default:
			release, err = github.LatestRelease(spec.repo, cfg.UserAgent, g.debugHTTP)
		}
		if err != nil {
			log.Printf("show %s: %v", spec.repo, err)
			code = mapError(err)
			continue
		}

		fmt.Printf("repo:     %s\n", spec.repo)
		fmt.Printf("provider: %s\n", spec.provider)
		if spec.host != "" {
			fmt.Printf("host:     %s\n", spec.host)
		}
		fmt.Printf("latest:   %s\n", release.TagName)

		// An entry with the same repo path on a different host is not this package.
		if entry := pkgList.Get(spec.repo, spec.alias); entry != nil && entry.Host == spec.host {
			fmt.Printf("tracked: %s", entry.Version)
			if entry.Version == release.TagName {
				fmt.Print(" (up to date)")
			} else {
				fmt.Print(" (update available)")
			}
			fmt.Println()
			if entry.BinaryName != "" {
				fmt.Printf("binary:  %s\n", entry.BinaryName)
			}
			if entry.BinDir != "" {
				fmt.Printf("bin_dir: %s\n", entry.BinDir)
			}
			if entry.Match != "" {
				fmt.Printf("match:   %s\n", entry.Match)
			}
			if entry.All {
				fmt.Printf("all:     true\n")
			}
			if entry.KeepVersion {
				fmt.Printf("pinned:  true\n")
			}
		} else {
			fmt.Println("tracked: no")
		}

		fmt.Printf("\nassets (%d):\n", len(release.Assets))
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		for _, a := range release.Assets {
			fmt.Fprintf(w, "  %s\t%s\n", a.Name, a.BrowserDownloadURL)
		}
		w.Flush()
	}
	return code
}

// validateRepo checks that repo is in the "owner/name" form.
func validateRepo(repo string) error {
	parts := strings.SplitN(repo, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("invalid repo %q: expected owner/name", repo)
	}
	return nil
}

// repoSpec holds a parsed repo argument.
type repoSpec struct {
	repo     string // "owner/name" (GitLab: "group[/subgroup]/name")
	provider string // "github" or "gitlab"
	host     string // self-hosted GitLab host; empty for github.com and gitlab.com
	alias    string // optional "repo:alias" suffix selecting one tool of a multi-tool repo
}

// key returns "repo" or "repo:alias", the form shown to the user.
func (s repoSpec) key() string {
	return packages.Key(s.repo, s.alias)
}

// splitAlias splits "owner/repo:alias" into its repo and alias. A colon only
// counts after the last slash, so it never touches URLs (https://...) or
// host:port parts.
func splitAlias(arg string) (repo, alias string) {
	i := strings.LastIndex(arg, ":")
	if i < 0 || i < strings.LastIndex(arg, "/") {
		return arg, ""
	}
	return arg[:i], arg[i+1:]
}

// parseRepoArg accepts either:
//   - "owner/repo"                          → uses the flag-level provider (default "github")
//   - "https://github.com/owner/repo[/...]" → provider = "github"
//   - "https://gitlab.com/group/repo[/...]" → provider = "gitlab"
//   - "https://<host>/group/repo[/...]"     → provider = "gitlab", <host> must be listed in gitlab_hosts
//
// The flagProvider is the value of --provider/-p and is used as a fallback
// when the argument is not a URL.
func parseRepoArg(arg, flagProvider string) (repoSpec, error) {
	if strings.HasPrefix(arg, "https://") || strings.HasPrefix(arg, "http://") {
		u, err := url.Parse(arg)
		if err != nil {
			return repoSpec{}, fmt.Errorf("invalid URL %q: %w", arg, err)
		}
		host := strings.ToLower(u.Host)
		path := strings.Trim(u.Path, "/")

		if host == "github.com" {
			// Extract up to two path segments: /owner/repo (ignore sub-paths like /releases)
			segments := strings.SplitN(path, "/", 3)
			if len(segments) < 2 || segments[0] == "" || segments[1] == "" {
				return repoSpec{}, fmt.Errorf("cannot extract owner/repo from URL %q", arg)
			}
			return repoSpec{repo: segments[0] + "/" + segments[1], provider: "github"}, nil
		}

		if !gitlab.IsKnownHost(host) {
			return repoSpec{}, fmt.Errorf("unsupported host %q in URL %q (add it to gitlab_hosts in the config)", u.Host, arg)
		}
		// GitLab project paths may include subgroups; GitLab UI sub-paths start at "/-/".
		path = gitlab.TrimPrefix(host, path)
		path, _, _ = strings.Cut(path, "/-/")
		path = strings.TrimSuffix(path, ".git")
		if !strings.Contains(path, "/") {
			return repoSpec{}, fmt.Errorf("cannot extract group/project from URL %q", arg)
		}
		spec := repoSpec{repo: path, provider: "gitlab"}
		if host != gitlab.DefaultHost {
			spec.host = host
		}
		return spec, nil
	}
	// Plain "owner/repo[:alias]" — use the flag-level provider.
	provider := flagProvider
	if provider == "" {
		provider = "github"
	}
	repo, alias := splitAlias(arg)
	if strings.Contains(arg, ":") && (alias == "" || strings.ContainsAny(alias, `/\ `)) {
		return repoSpec{}, fmt.Errorf("invalid alias in %q: expected owner/repo:alias", arg)
	}
	return repoSpec{repo: repo, provider: provider, alias: alias}, nil
}

// mapError translates domain errors to exit codes.
func mapError(err error) int {
	if errors.Is(err, asset.ErrNoAsset) {
		return exitNoAsset
	}
	return exitGeneral
}

// pkgListFile returns the path to packages.yaml, which lives next to the
// effective config file (--config, then WPKGET_CONFIG, then the default).
func pkgListFile(cfgPath string) string {
	if p := config.Path(cfgPath); p != "" {
		return filepath.Join(filepath.Dir(p), "packages.yaml")
	}
	return filepath.Join(config.DefaultDir(), "packages.yaml")
}

func usage() {
	fmt.Fprintf(os.Stderr, "wpkget %s\n", version)
	fmt.Fprint(os.Stderr, strings.ReplaceAll(`
Usage: wpkget [flags] <command> [args]

Commands:
  install <repo> [...]         install latest release (GitHub by default)
           [--provider/-p <p>] source provider: github (default), gitlab, sysinternals, agilebits or herdr
           [--name <binary>]   rename the installed binary (single repo only)
           [--match <pattern>] glob pattern to select the release asset
                               (e.g. --match "*windows-amd64*.zip")
           [--all]             copy all archive contents (files + folders) to bin-dir
           [--bin-dir <path>]  destination directory for this package (saved per-package)
           [-r/--file <list>]  also install the packages in a file (one per line, same
                               options as above; blank lines and # comments are ignored)
  get     <repo> [...]         download a release without installing or tracking it
           [--tag/-t <tag>]    release tag (default: the latest release)
           [--out/-o <dir>]    output directory (default: current directory)
           [--match <pattern>] glob pattern to select the release asset
           [--name <binary>]   name for the extracted binary (single repo only)
           [--all]             extract everything into <repo>-<tag>/
           [--no-extract]      keep the downloaded file as is
           [--force]           overwrite an existing destination
  update  [<repo> ...]         update all tracked packages, or only the given ones
  list    [-v]                 list tracked packages and their versions
                               -v: include resolved download URL
  check                        show latest available version for each tracked package
  export  [-o <file>]          print the tracked packages as a list file for "install -r"
                               (stdout by default; -o never overwrites an existing file)
  remove  <user/repo> [...]    remove packages from tracking (binary not deleted)
  url     <user/repo> [...]    print the download URL without installing
           [--provider/-p <p>] source provider: github (default), gitlab, sysinternals, agilebits or herdr
  show    <user/repo> [...]    show package details and all available release assets
           [--provider/-p <p>] source provider: github (default), gitlab, sysinternals, agilebits or herdr
  config  <sub>                manage the config file
           open [packages]     open the file in $VISUAL/$EDITOR or the OS default app
           path [packages]     print the file path
           check               validate syntax (unknown keys) and GitLab hosts (CA, token)
           show                print the loaded config with secrets masked
  version                      print version and exit

Repo argument formats:
  owner/repo                          GitHub (default)
  https://github.com/owner/repo       GitHub (explicit URL)
  https://gitlab.com/group/repo[/...] GitLab (auto-detected from URL)
  https://<host>/group/repo           self-hosted GitLab (host must be in gitlab_hosts)
  owner/repo --provider gitlab        GitLab (explicit flag)
  owner/repo:alias                    one tool of a multi-tool repo: assets whose name contains
                                      "alias" are considered and the binary is named "alias"
  sysinternals/<tool> -p sysinternals Sysinternals zip, e.g. sysinternals/process-explorer
  agilebits/<product> -p agilebits    AgileBits zip, e.g. agilebits/CLI2 (1Password CLI)
  herdr/<app|core> -p herdr           Herdr manifest, e.g. herdr/app

Flags (accepted anywhere on the command line):
  --config    <path>   config file (default: {{CONFIG_PATH}})
  --bin-dir   <path>   destination directory (overrides config)
  --user-agent <ua>    User-Agent header for HTTP requests (overrides config)
  --dry-run            show what would be done without installing
  --verbose            enable verbose output
  --debug              print step-by-step diagnostic output
  --debug-http         dump outgoing HTTP requests and response bodies
  --progress  <mode>   download progress bar: auto (default), always, never
  --min-age   <dur>    only use releases published at least this long ago, e.g. 48h; 0 disables (config: min_release_age)
  --modern, --no-modern  modern terminal output: colors, aligned columns, live progress (config: modern_term)
  --quiet, -q          modern output: hide up-to-date and pinned packages

Exit codes:
  0  success
  1  general error
  2  no suitable asset found
  3  network or API error
`, "{{CONFIG_PATH}}", defaultConfigPath()))
}

// defaultConfigPath returns the platform-specific default config file path
// shown in the usage text.
func defaultConfigPath() string {
	dir := config.DefaultDir()
	if dir == "" {
		return "<user config dir>/wpkget/config.yaml"
	}
	return filepath.Join(dir, "config.yaml")
}
