package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

//go:embed package.json
var packageJSON []byte

func cliVersion() string {
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(packageJSON, &pkg); err == nil && pkg.Version != "" {
		return pkg.Version
	}
	return "dev"
}

const (
	exitOK       = 0
	exitRuntime  = 1
	exitUsage    = 2
	exitNotFound = 3
	exitConflict = 4
)

const (
	errInvalidArgument      = "invalid_argument"
	errConfirmationRequired = "confirmation_required"
	errNotFoundCode         = "not_found"
	errConflictCode         = "conflict"
	errInternalError        = "internal_error"
)

type cliError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Exit    int    `json:"-"`
}

func (e *cliError) Error() string { return e.Message }

func usageErr(format string, args ...any) error {
	return &cliError{Code: errInvalidArgument, Message: fmt.Sprintf(format, args...), Exit: exitUsage}
}

func confirmErr(format string, args ...any) error {
	return &cliError{Code: errConfirmationRequired, Message: fmt.Sprintf(format, args...), Exit: exitUsage}
}

func notFoundErr(format string, args ...any) error {
	return &cliError{Code: errNotFoundCode, Message: fmt.Sprintf(format, args...), Exit: exitNotFound}
}

func conflictErr(format string, args ...any) error {
	return &cliError{Code: errConflictCode, Message: fmt.Sprintf(format, args...), Exit: exitConflict}
}

// shouldRunCLI reports whether main should run the headless CLI instead of
// launching the GUI application. It must not invoke any mygo backend APIs.
func shouldRunCLI(args []string, goos string) bool {
	if len(args) <= 1 {
		if goos == "darwin" {
			if len(args) == 0 || filepath.Base(args[0]) == "tori" {
				return true
			}
			return !strings.Contains(args[0], ".app/Contents/MacOS/")
		}
		return false
	}
	if goos == "darwin" {
		if strings.HasPrefix(args[1], "-psn_") ||
			strings.HasPrefix(args[1], "-NS") ||
			strings.HasPrefix(args[1], "-Apple") {
			return false
		}
	}
	if len(args) == 2 && strings.HasPrefix(strings.ToLower(args[1]), "tori://") {
		return false
	}
	return true
}

type cliFlagDef struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Type        string   `json:"type"` // "string", "int", "bool", "string[]"
	Default     any      `json:"default,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Env         string   `json:"env,omitempty"`
	Description string   `json:"description"`
}

type cliArgDef struct {
	Name        string `json:"name"`
	Required    bool   `json:"required,omitempty"`
	Variadic    bool   `json:"variadic,omitempty"`
	Description string `json:"description"`
}

type cliCmdDef struct {
	Path        []string                               `json:"path"`
	Aliases     []string                               `json:"aliases,omitempty"`
	Summary     string                                 `json:"summary"`
	Description string                                 `json:"description,omitempty"`
	Args        []cliArgDef                            `json:"args,omitempty"`
	Flags       []cliFlagDef                           `json:"flags,omitempty"`
	Examples    []string                               `json:"examples,omitempty"`
	Mutates     bool                                   `json:"mutates"`
	Destructive bool                                   `json:"destructive,omitempty"`
	NoStore     bool                                   `json:"-"`
	Run         func(*cliCtx, *parsedArgs) (any, error) `json:"-"`
}

type cliGlobalOpts struct {
	Library string
	Dev     bool
	Format  string
	Pretty  bool
	Help    bool
	Version bool
}

type cliCtx struct {
	stdin     io.Reader
	stdout    io.Writer
	stderr    io.Writer
	opts      cliGlobalOpts
	store     *Store
	cfg       *config
	isDefault bool
	appDir    string
}

type parsedArgs struct {
	pos     []string
	strings map[string]string
	ints    map[string]int
	bools   map[string]bool
	lists   map[string][]string
	seen    map[string]bool
}

func newParsedArgs() *parsedArgs {
	return &parsedArgs{
		strings: map[string]string{},
		ints:    map[string]int{},
		bools:   map[string]bool{},
		lists:   map[string][]string{},
		seen:    map[string]bool{},
	}
}

func (p *parsedArgs) has(name string) bool       { return p.seen[name] }
func (p *parsedArgs) str(name string) string     { return p.strings[name] }
func (p *parsedArgs) int(name string) int        { return p.ints[name] }
func (p *parsedArgs) bool(name string) bool      { return p.bools[name] }
func (p *parsedArgs) list(name string) []string  { return p.lists[name] }

var cliGlobalFlags = []cliFlagDef{
	{Name: "library", Type: "string", Env: "TORI_LIBRARY", Description: "Path to Tori library directory (overrides settings.json)"},
	{Name: "dev", Type: "bool", Env: "TORI_DEV", Description: "Use the Tori Dev library directory"},
	{Name: "format", Short: "f", Type: "string", Default: "json", Enum: []string{"json", "text"}, Env: "TORI_FORMAT", Description: "Output format (json or text)"},
	{Name: "json", Type: "bool", Description: "Output JSON (shorthand for --format json)"},
	{Name: "text", Type: "bool", Description: "Output human-readable plain text (shorthand for --format text)"},
	{Name: "pretty", Type: "bool", Description: "Pretty-print JSON output with indentation"},
	{Name: "help", Short: "h", Type: "bool", Description: "Show help for a command"},
	{Name: "version", Short: "v", Type: "bool", Description: "Show version information"},
}

var cliGroupAliases = map[string]string{
	"posts":       "post",
	"tags":        "tag",
	"tasks":       "task",
	"attachments": "attachment",
	"file":        "attachment",
	"files":       "attachment",
}

var cliGroupSummaries = map[string]string{
	"post":       "Create, read, update, thread, and delete posts",
	"tag":        "List, create, update, reorder, and delete tags",
	"task":       "List and toggle checklist tasks inside posts",
	"trash":      "Inspect, restore, or permanently purge trashed posts",
	"attachment": "Inspect, add, and discard attachments",
}

var cliGroupOrder = []string{"post", "tag", "task", "trash", "attachment"}

func defaultGlobalOpts() cliGlobalOpts {
	opts := cliGlobalOpts{
		Library: strings.TrimSpace(os.Getenv("TORI_LIBRARY")),
		Format:  "json",
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("TORI_DEV"))); v == "1" || v == "true" {
		opts.Dev = true
	}
	if f := strings.ToLower(strings.TrimSpace(os.Getenv("TORI_FORMAT"))); f != "" {
		opts.Format = f
	}
	return opts
}

func runCLI(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts := defaultGlobalOpts()

	if len(args) == 0 {
		renderRootHelp(stdout)
		return exitOK
	}

	cmds := cliRegistry()
	cmd, group, parsed, err := parseCLIArgs(args, cmds, &opts)
	if err != nil {
		writeCLIError(stderr, err, opts)
		return exitCodeOf(err)
	}

	if opts.Version && cmd == nil && group == "" {
		cmd = findCommand(cmds, []string{"version"})
	}

	if opts.Help || (cmd == nil && group == "") {
		switch {
		case cmd != nil:
			renderCmdHelp(stdout, cmd)
		case group != "":
			renderGroupHelp(stdout, cmds, group)
		default:
			renderRootHelp(stdout)
		}
		return exitOK
	}
	if cmd == nil && group != "" {
		renderGroupHelp(stdout, cmds, group)
		return exitOK
	}

	if opts.Format != "json" && opts.Format != "text" {
		errOpts := opts
		errOpts.Format = "json"
		writeCLIError(stderr, usageErr("invalid TORI_FORMAT %q (must be json or text)", opts.Format), errOpts)
		return exitUsage
	}

	// Special built-ins that write directly or need no store.
	if len(cmd.Path) == 1 && cmd.Path[0] == "help" {
		return runHelpCmd(cmds, parsed.pos, stdout, stderr, opts)
	}

	ctx := &cliCtx{
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
		opts:   opts,
	}

	if !cmd.NoStore {
		store, cfg, appDir, isDefault, err := openCLIStore(opts)
		if err != nil {
			writeCLIError(stderr, err, opts)
			return exitCodeOf(err)
		}
		defer store.Close()
		ctx.store = store
		ctx.cfg = cfg
		ctx.appDir = appDir
		ctx.isDefault = isDefault
	}

	res, err := cmd.Run(ctx, parsed)
	if err != nil {
		writeCLIError(stderr, err, opts)
		return exitCodeOf(err)
	}

	if opts.Format == "text" {
		if err := renderText(stdout, res); err != nil {
			writeCLIError(stderr, err, opts)
			return exitCodeOf(err)
		}
	} else {
		if err := writeJSON(stdout, res, opts.Pretty); err != nil {
			writeCLIError(stderr, err, opts)
			return exitCodeOf(err)
		}
	}
	return exitOK
}

func runHelpCmd(cmds []*cliCmdDef, args []string, stdout, stderr io.Writer, opts cliGlobalOpts) int {
	if len(args) == 0 {
		renderRootHelp(stdout)
		return exitOK
	}
	if cmd := resolveCommandToken(cmds, args); cmd != nil {
		renderCmdHelp(stdout, cmd)
		return exitOK
	}
	if len(args) == 1 {
		if g := resolveGroupToken(args[0]); g != "" {
			renderGroupHelp(stdout, cmds, g)
			return exitOK
		}
	}
	writeCLIError(stderr, notFoundErr("unknown command %q", strings.Join(args, " ")), opts)
	return exitNotFound
}

func resolveGroupToken(tok string) string {
	low := strings.ToLower(tok)
	if _, ok := cliGroupSummaries[low]; ok {
		return low
	}
	if g, ok := cliGroupAliases[low]; ok {
		return g
	}
	return ""
}

func resolveCommandToken(cmds []*cliCmdDef, tokens []string) *cliCmdDef {
	if len(tokens) == 0 {
		return nil
	}
	if len(tokens) == 1 {
		low := strings.ToLower(tokens[0])
		for _, c := range cmds {
			if len(c.Path) == 1 && (c.Path[0] == low || slices.Contains(c.Aliases, low)) {
				return c
			}
		}
		return nil
	}
	g := resolveGroupToken(tokens[0])
	if g == "" {
		return nil
	}
	sub := strings.ToLower(tokens[1])
	for _, c := range cmds {
		if len(c.Path) == 2 && c.Path[0] == g && (c.Path[1] == sub || slices.Contains(c.Aliases, sub)) {
			return c
		}
	}
	return nil
}

func findCommand(cmds []*cliCmdDef, path []string) *cliCmdDef {
	for _, c := range cmds {
		if slices.Equal(c.Path, path) {
			return c
		}
	}
	return nil
}

func findFlag(defs []cliFlagDef, name string, isShort bool) (cliFlagDef, bool) {
	for _, f := range defs {
		if isShort {
			if f.Short != "" && f.Short == name {
				return f, true
			}
		} else if f.Name == name {
			return f, true
		}
	}
	return cliFlagDef{}, false
}

func applyGlobalFlag(opts *cliGlobalOpts, f cliFlagDef, val string) error {
	switch f.Name {
	case "library":
		opts.Library = val
	case "dev":
		b, err := parseBoolVal(val)
		if err != nil {
			return usageErr("invalid boolean value %q for --%s", val, f.Name)
		}
		opts.Dev = b
	case "format":
		low := strings.ToLower(val)
		if low != "json" && low != "text" {
			return usageErr("invalid --format %q (must be json or text)", val)
		}
		opts.Format = low
	case "json":
		b, err := parseBoolVal(val)
		if err != nil {
			return usageErr("invalid boolean value %q for --json", val)
		}
		if b {
			opts.Format = "json"
		}
	case "text":
		b, err := parseBoolVal(val)
		if err != nil {
			return usageErr("invalid boolean value %q for --text", val)
		}
		if b {
			opts.Format = "text"
		}
	case "pretty":
		b, err := parseBoolVal(val)
		if err != nil {
			return usageErr("invalid boolean value %q for --pretty", val)
		}
		opts.Pretty = b
	case "help":
		b, err := parseBoolVal(val)
		if err != nil {
			return usageErr("invalid boolean value %q for --help", val)
		}
		opts.Help = b
	case "version":
		b, err := parseBoolVal(val)
		if err != nil {
			return usageErr("invalid boolean value %q for --version", val)
		}
		opts.Version = b
	}
	return nil
}

func parseBoolVal(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "1", "true", "yes":
		return true, nil
	case "0", "false", "no":
		return false, nil
	default:
		return false, errors.New("invalid bool")
	}
}

func splitFlagToken(arg string) (name string, isShort bool, inlineVal string, hasInline bool, ok bool) {
	if arg == "-" || arg == "--" || !strings.HasPrefix(arg, "-") {
		return "", false, "", false, false
	}
	if !strings.HasPrefix(arg, "--") && (arg[1] == ' ' || arg[1] == '\t' || arg[1] == '\n') {
		return "", false, "", false, false
	}
	if strings.HasPrefix(arg, "--") {
		raw := arg[2:]
		if k, v, found := strings.Cut(raw, "="); found {
			return k, false, v, true, true
		}
		return raw, false, "", false, true
	}
	raw := arg[1:]
	if k, v, found := strings.Cut(raw, "="); found {
		return k, true, v, true, true
	}
	return raw, true, "", false, true
}

func parseCLIArgs(args []string, cmds []*cliCmdDef, opts *cliGlobalOpts) (*cliCmdDef, string, *parsedArgs, error) {
	var (
		cmd       *cliCmdDef
		group     string
		remaining []string
		endFlags  bool
	)

	// Pass 1: parse leading global flags and resolve the command / group path.
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if endFlags {
			remaining = append(remaining, arg)
			continue
		}
		if arg == "--" {
			endFlags = true
			remaining = append(remaining, arg)
			continue
		}
		if name, isShort, inlineVal, hasInline, isFlag := splitFlagToken(arg); isFlag {
			f, ok := findFlag(cliGlobalFlags, name, isShort)
			if !ok {
				return nil, "", nil, usageErr("unknown flag %q (run 'tori help' for usage)", arg)
			}
			val := inlineVal
			if f.Type == "bool" {
				if !hasInline {
					val = "true"
				}
			} else if !hasInline {
				if i+1 >= len(args) {
					return nil, "", nil, usageErr("flag %s requires a value", flagLabel(f))
				}
				i++
				val = args[i]
			}
			if err := applyGlobalFlag(opts, f, val); err != nil {
				return nil, "", nil, err
			}
			continue
		}

		// Non-flag token: resolve top-level command, group, or subcommand.
		if group == "" {
			if c := resolveCommandToken(cmds, []string{arg}); c != nil {
				cmd = c
				remaining = append(remaining, args[i+1:]...)
				break
			}
			if g := resolveGroupToken(arg); g != "" {
				group = g
				continue
			}
			return nil, "", nil, usageErr("unknown command %q (run 'tori help' for usage)", arg)
		}

		// Group is selected; this token must name a subcommand.
		if c := resolveCommandToken(cmds, []string{group, arg}); c != nil {
			cmd = c
			remaining = append(remaining, args[i+1:]...)
			break
		}
		return nil, "", nil, usageErr("unknown subcommand %q for %q (run 'tori %s --help')", arg, group, group)
	}

	parsed := newParsedArgs()
	if cmd == nil {
		return nil, group, parsed, nil
	}

	// Pass 2: parse command-specific flags, interleaved global flags, and positional args.
	endFlags = false
	for i := 0; i < len(remaining); i++ {
		arg := remaining[i]
		if endFlags {
			parsed.pos = append(parsed.pos, arg)
			continue
		}
		if arg == "--" {
			endFlags = true
			continue
		}
		if name, isShort, inlineVal, hasInline, isFlag := splitFlagToken(arg); isFlag {
			// Command-local flags take precedence over global flags of the same name
			// (e.g. `attachment add-text --text "..."`).
			if f, ok := findFlag(cmd.Flags, name, isShort); ok {
				val := inlineVal
				if f.Type == "bool" {
					if !hasInline {
						val = "true"
					}
					b, err := parseBoolVal(val)
					if err != nil {
						return nil, "", nil, usageErr("invalid boolean value %q for --%s", val, f.Name)
					}
					parsed.bools[f.Name] = b
					parsed.seen[f.Name] = true
					continue
				}
				if !hasInline {
					if i+1 >= len(remaining) {
						return nil, "", nil, usageErr("flag %s requires a value", flagLabel(f))
					}
					i++
					val = remaining[i]
				}
				switch f.Type {
				case "string":
					if len(f.Enum) > 0 && !slices.Contains(f.Enum, val) {
						return nil, "", nil, usageErr("invalid value %q for --%s (expected: %s)", val, f.Name, strings.Join(f.Enum, ", "))
					}
					parsed.strings[f.Name] = val
				case "int":
					n, err := strconv.Atoi(val)
					if err != nil {
						return nil, "", nil, usageErr("invalid integer %q for --%s", val, f.Name)
					}
					parsed.ints[f.Name] = n
				case "string[]":
					parsed.lists[f.Name] = append(parsed.lists[f.Name], val)
				}
				parsed.seen[f.Name] = true
				continue
			}

			if gf, ok := findFlag(cliGlobalFlags, name, isShort); ok {
				val := inlineVal
				if gf.Type == "bool" {
					if !hasInline {
						val = "true"
					}
				} else if !hasInline {
					if i+1 >= len(remaining) {
						return nil, "", nil, usageErr("flag %s requires a value", flagLabel(gf))
					}
					i++
					val = remaining[i]
				}
				if err := applyGlobalFlag(opts, gf, val); err != nil {
					return nil, "", nil, err
				}
				continue
			}

			return nil, "", nil, usageErr("unknown flag %q for %q (run 'tori %s --help')", arg, strings.Join(cmd.Path, " "), strings.Join(cmd.Path, " "))
		}
		parsed.pos = append(parsed.pos, arg)
	}

	// Skip required flag/arg validation when --help is requested.
	if opts.Help {
		return cmd, group, parsed, nil
	}

	for _, f := range cmd.Flags {
		if f.Required && !parsed.seen[f.Name] {
			return nil, "", nil, usageErr("missing required flag --%s", f.Name)
		}
	}

	return cmd, group, parsed, nil
}

func flagLabel(f cliFlagDef) string {
	if f.Short != "" {
		return fmt.Sprintf("-%s/--%s", f.Short, f.Name)
	}
	return "--" + f.Name
}

func openCLIStore(opts cliGlobalOpts) (store *Store, cfg *config, appDir string, isDefault bool, err error) {
	if opts.Library != "" {
		dir, err := expandTilde(opts.Library)
		if err != nil {
			return nil, nil, "", false, err
		}
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		} else {
			dir = filepath.Clean(dir)
		}
		if !isLibrary(dir) {
			return nil, nil, "", false, notFoundErr("library not found at %s (run 'tori init --library %s' to create one)", dir, dir)
		}
		s, err := OpenStore(dir)
		if err != nil {
			return nil, nil, "", false, err
		}
		return s, nil, "", false, nil
	}

	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return nil, nil, "", false, err
	}
	appName := "Tori"
	if opts.Dev {
		appName = "Tori Dev"
	}
	appDir = filepath.Join(cfgDir, appName)
	c := loadConfig(filepath.Join(appDir, "settings.json"))
	if lib := c.get().Library; lib != "" {
		libDir, err := expandTilde(lib)
		if err != nil {
			return nil, nil, "", false, err
		}
		libDir = filepath.Clean(libDir)
		if !isLibrary(libDir) {
			return nil, nil, "", false, notFoundErr("library not found at %s (connect its drive/folder or pass --library)", libDir)
		}
		s, err := OpenStore(libDir)
		if err != nil {
			return nil, nil, "", false, err
		}
		return s, c, appDir, false, nil
	}

	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return nil, nil, "", false, err
	}
	s, err := OpenStore(appDir)
	if err != nil {
		return nil, nil, "", false, err
	}
	return s, c, appDir, true, nil
}

func expandTilde(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

func exitCodeOf(err error) int {
	var ce *cliError
	if errors.As(err, &ce) && ce.Exit != 0 {
		return ce.Exit
	}
	return exitRuntime
}

func writeJSON(w io.Writer, v any, pretty bool) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(v)
}

func writeCLIError(w io.Writer, err error, opts cliGlobalOpts) {
	var ce *cliError
	if !errors.As(err, &ce) {
		ce = &cliError{Code: errInternalError, Message: err.Error(), Exit: exitRuntime}
	}
	if opts.Format == "text" {
		fmt.Fprintf(w, "error: %s\n", ce.Message)
		return
	}
	_ = writeJSON(w, struct {
		Error *cliError `json:"error"`
	}{Error: ce}, opts.Pretty)
}

type cliSchemaOutput struct {
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	SchemaVersion int               `json:"schemaVersion"`
	DefaultFormat string            `json:"defaultFormat"`
	ExitCodes     map[string]string `json:"exitCodes"`
	GlobalFlags   []cliFlagDef      `json:"globalFlags"`
	Commands      []*cliCmdDef      `json:"commands"`
}

func buildSchema(cmds []*cliCmdDef, filter []string) (cliSchemaOutput, error) {
	out := cliSchemaOutput{
		Name:          "tori",
		Version:       cliVersion(),
		SchemaVersion: schemaVersion,
		DefaultFormat: "json",
		ExitCodes: map[string]string{
			"0": "ok",
			"1": "runtime_error",
			"2": "usage_or_validation_error",
			"3": "not_found",
			"4": "conflict",
		},
		GlobalFlags: cliGlobalFlags,
		Commands:    cmds,
	}
	if len(filter) == 0 {
		return out, nil
	}
	if len(filter) > 2 {
		return cliSchemaOutput{}, notFoundErr("unknown command %q", strings.Join(filter, " "))
	}
	norm := slices.Clone(filter)
	if g := resolveGroupToken(norm[0]); g != "" {
		norm[0] = g
	} else if c := resolveCommandToken(cmds, []string{norm[0]}); c != nil {
		norm[0] = c.Path[0]
	}
	if len(norm) == 2 {
		if c := resolveCommandToken(cmds, norm); c != nil {
			norm[1] = c.Path[1]
		}
	}
	var matched []*cliCmdDef
	for _, c := range cmds {
		if len(c.Path) < len(norm) {
			continue
		}
		if slices.Equal(c.Path[:len(norm)], norm) {
			matched = append(matched, c)
		}
	}
	if len(matched) == 0 {
		return cliSchemaOutput{}, notFoundErr("unknown command %q", strings.Join(filter, " "))
	}
	out.Commands = matched
	return out, nil
}
