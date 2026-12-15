package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

func renderText(w io.Writer, v any) error {
	switch x := v.(type) {
	case nil:
		return nil
	case cliVersionInfo:
		_, err := fmt.Fprintf(w, "tori %s (schema v%d)\n", x.Version, x.SchemaVersion)
		return err
	case cliInfo:
		var flags []string
		if x.IsDefault {
			flags = append(flags, "default")
		}
		if x.Dev {
			flags = append(flags, "dev")
		}
		suffix := ""
		if len(flags) > 0 {
			suffix = " (" + strings.Join(flags, ", ") + ")"
		}
		fmt.Fprintf(w, "Tori %s\n", x.Version)
		fmt.Fprintf(w, "Library: %s%s\n", x.LibraryPath, suffix)
		fmt.Fprintf(w, "Posts: %d active (%d posts, %d articles), %d favorites, %d untagged, %d in trash; %d open tasks\n", x.Counts.All, x.Counts.Posts, x.Counts.Articles, x.Counts.Favorites, x.Counts.Untagged, x.Counts.Trash, x.Counts.Tasks)
		fmt.Fprintf(w, "Attachments: %d (%s)\n", x.Attachments, formatBytes(x.SizeBytes))
		fmt.Fprintf(w, "Look: appearance=%s font=%s fontSize=%dpx\n", x.Look.Appearance, x.Look.Font, x.Look.FontSize)
		if len(x.Tags) > 0 {
			fmt.Fprintln(w, "Tags:")
			for _, t := range x.Tags {
				fmt.Fprintf(w, "  %s %s (%s, %d posts)\n", t.Icon, t.Name, t.ID, t.Count)
			}
		}
		return nil
	case cliPost:
		renderTextPost(w, x)
		return nil
	case cliFeedPage:
		if len(x.Posts) == 0 {
			_, err := fmt.Fprintln(w, "(no posts)")
			return err
		}
		for i, p := range x.Posts {
			if i > 0 {
				fmt.Fprintln(w)
			}
			renderTextPost(w, p)
		}
		if x.HasMore && x.NextCursor != "" {
			fmt.Fprintf(w, "\nMore available: --cursor %s\n", x.NextCursor)
		}
		return nil
	case cliThread:
		fmt.Fprintf(w, "Thread root: %s\n", x.Root)
		for _, p := range x.Posts {
			fmt.Fprintln(w)
			if slices.Contains(x.Backlinks, p.ID) {
				fmt.Fprintln(w, "(links to this thread)")
			}
			renderTextPost(w, p)
		}
		if x.HasMore {
			if x.NextCursor != "" {
				fmt.Fprintf(w, "\nMore older posts: --cursor %s\n", x.NextCursor)
			} else {
				fmt.Fprintln(w, "\n(more posts in thread)")
			}
		}
		return nil
	case cliTaskList:
		if len(x.Tasks) == 0 {
			_, err := fmt.Fprintln(w, "(no tasks)")
			return err
		}
		for _, t := range x.Tasks {
			box := "[ ]"
			if t.Done {
				box = "[x]"
			}
			tagPart := ""
			if len(t.Tags) > 0 {
				names := make([]string, len(t.Tags))
				for i, tg := range t.Tags {
					names[i] = "#" + tg.Name
				}
				tagPart = "  (" + strings.Join(names, ", ") + ")"
			}
			fmt.Fprintf(w, "%s %s:%d %s%s\n", box, t.PostID, t.Line, t.Text, tagPart)
		}
		if x.HasMore {
			fmt.Fprintln(w, "(more tasks matched; pass a higher --limit)")
		}
		return nil
	case []Tag:
		if len(x) == 0 {
			_, err := fmt.Fprintln(w, "(no tags)")
			return err
		}
		for _, t := range x {
			fmt.Fprintf(w, "%s %s (%s, %s, %d posts)\n", t.Icon, t.Name, t.ID, t.Color, t.Count)
		}
		return nil
	case Tag:
		_, err := fmt.Fprintf(w, "%s %s (%s, %s, %d posts)\n", x.Icon, x.Name, x.ID, x.Color, x.Count)
		return err
	case []DayCount:
		if len(x) == 0 {
			_, err := fmt.Fprintln(w, "(no activity)")
			return err
		}
		for _, d := range x {
			fmt.Fprintf(w, "%s  %d\n", d.Day, d.Count)
		}
		return nil
	case cliAttachment:
		fmt.Fprintf(w, "%s  %s  %s (%s, %s)\n", x.ID, x.Kind, x.Name, x.Mime, formatBytes(x.Size))
		if x.PostID != "" {
			fmt.Fprintf(w, "Post: %s\n", x.PostID)
		}
		if x.Path != "" {
			fmt.Fprintf(w, "Path: %s\n", x.Path)
		}
		if x.Text != "" {
			fmt.Fprintf(w, "Text:\n%s\n", x.Text)
		}
		return nil
	case cliExportResult:
		_, err := fmt.Fprintf(w, "Exported %d posts and %d tags to %s\n", x.Posts, x.Tags, x.Path)
		return err
	case cliExportStdout, cliSchemaOutput:
		return writeJSON(w, x, true)
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = fmt.Sprintf("%s=%v", k, x[k])
		}
		_, err := fmt.Fprintln(w, strings.Join(parts, " "))
		return err
	default:
		return writeJSON(w, x, true)
	}
}

func renderTextPost(w io.Writer, p cliPost) {
	header := fmt.Sprintf("%s · %s", p.ID, p.CreatedAt)
	if p.Title != "" {
		header += " · article"
	}
	if p.Author != "" {
		header += " · by @" + p.Author
	}
	if p.Favorite {
		header += " ★"
	}
	if p.Deleted {
		header += " [TRASH]"
	}
	if p.ReplyTo == deletedRef {
		header += " · reply to deleted post"
	} else if p.ReplyTo != "" {
		header += fmt.Sprintf(" · reply to %s", p.ReplyTo)
	}
	if len(p.Tags) > 0 {
		tags := make([]string, len(p.Tags))
		for i, t := range p.Tags {
			if t.Name != "" {
				tags[i] = "#" + t.Name
			} else {
				tags[i] = t.ID
			}
		}
		header += " · " + strings.Join(tags, " ")
	}
	fmt.Fprintln(w, header)
	if p.Title != "" {
		fmt.Fprintln(w, "# "+p.Title)
	}
	if p.Body != "" {
		fmt.Fprintln(w, p.Body)
	}
	if p.Ref != nil {
		refBody := strings.ReplaceAll(strings.TrimSpace(p.Ref.Body), "\n", " ")
		if len(refBody) > 120 {
			refBody = refBody[:117] + "..."
		}
		if refBody == "" && len(p.Ref.Attachments) > 0 {
			refBody = fmt.Sprintf("[%d attachment(s)]", len(p.Ref.Attachments))
		}
		fmt.Fprintf(w, "  > %s: %s\n", p.Ref.ID, refBody)
	}
	for _, a := range p.Attachments {
		loc := a.Path
		if loc == "" {
			loc = fmt.Sprintf("%d chars", len(a.Text))
		}
		fmt.Fprintf(w, "  [%s] %s (%s) -> %s\n", a.Kind, a.Name, a.ID, loc)
	}
	if p.Replies > 0 || p.Backlinks > 0 {
		fmt.Fprintf(w, "  replies=%d backlinks=%d\n", p.Replies, p.Backlinks)
	}
}

func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func renderRootHelp(w io.Writer) {
	cmds := cliRegistry()
	fmt.Fprintln(w, "Tori — personal local-first microblog CLI")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  tori [global flags] <command> [args] [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Command groups:")
	for _, g := range cliGroupOrder {
		fmt.Fprintf(w, "  %-14s %s\n", g, cliGroupSummaries[g])
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Top-level commands:")
	for _, c := range cmds {
		if len(c.Path) == 1 {
			fmt.Fprintf(w, "  %-14s %s\n", c.Path[0], c.Summary)
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Global flags:")
	renderFlagList(w, cliGlobalFlags)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Notes:")
	fmt.Fprintln(w, "  - Output defaults to compact JSON on stdout; use --pretty or --text.")
	fmt.Fprintln(w, "  - Errors are written to stderr as JSON (or plain text with --text).")
	fmt.Fprintln(w, "  - AI agents: run 'tori schema' for a machine-readable command & flag specification.")
	fmt.Fprintln(w, "  - Run 'tori <group> --help' or 'tori <command> --help' for details.")
}

func renderGroupHelp(w io.Writer, cmds []*cliCmdDef, group string) {
	fmt.Fprintf(w, "tori %s — %s\n\n", group, cliGroupSummaries[group])
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintf(w, "  tori %s <subcommand> [args] [flags]\n\n", group)
	fmt.Fprintln(w, "Subcommands:")
	for _, c := range cmds {
		if len(c.Path) == 2 && c.Path[0] == group {
			name := c.Path[1]
			if len(c.Args) > 0 {
				var parts []string
				for _, a := range c.Args {
					parts = append(parts, formatArgUsage(a))
				}
				name += " " + strings.Join(parts, " ")
			}
			fmt.Fprintf(w, "  %-28s %s\n", name, c.Summary)
		}
	}
	fmt.Fprintf(w, "\nRun 'tori %s <subcommand> --help' for flags and examples.\n", group)
}

func renderCmdHelp(w io.Writer, cmd *cliCmdDef) {
	full := strings.Join(cmd.Path, " ")
	fmt.Fprintf(w, "tori %s — %s\n\n", full, cmd.Summary)
	if cmd.Description != "" {
		fmt.Fprintf(w, "%s\n\n", cmd.Description)
	}
	fmt.Fprintln(w, "Usage:")
	usage := "  tori " + full
	for _, a := range cmd.Args {
		usage += " " + formatArgUsage(a)
	}
	if len(cmd.Flags) > 0 {
		usage += " [flags]"
	}
	fmt.Fprintln(w, usage)
	if len(cmd.Aliases) > 0 {
		fmt.Fprintf(w, "\nAliases: %s\n", strings.Join(cmd.Aliases, ", "))
	}
	if len(cmd.Args) > 0 {
		fmt.Fprintln(w, "\nArguments:")
		for _, a := range cmd.Args {
			req := "optional"
			if a.Required {
				req = "required"
			}
			fmt.Fprintf(w, "  %-18s %s (%s)\n", formatArgUsage(a), a.Description, req)
		}
	}
	if len(cmd.Flags) > 0 {
		fmt.Fprintln(w, "\nFlags:")
		renderFlagList(w, cmd.Flags)
	}
	fmt.Fprintln(w, "\nGlobal flags:")
	renderFlagList(w, cliGlobalFlags)
	if len(cmd.Examples) > 0 {
		fmt.Fprintln(w, "\nExamples:")
		for _, ex := range cmd.Examples {
			fmt.Fprintf(w, "  %s\n", ex)
		}
	}
}

func formatArgUsage(a cliArgDef) string {
	s := a.Name
	if a.Variadic {
		s += "..."
	}
	if a.Required {
		return "<" + s + ">"
	}
	return "[" + s + "]"
}

func renderFlagList(w io.Writer, flags []cliFlagDef) {
	for _, f := range flags {
		left := "  "
		if f.Short != "" {
			left += "-" + f.Short + ", "
		} else {
			left += "    "
		}
		left += "--" + f.Name
		if f.Type != "bool" {
			left += " <" + f.Type + ">"
		}
		desc := f.Description
		if f.Default != nil {
			desc += fmt.Sprintf(" (default: %v)", f.Default)
		}
		if f.Required {
			desc += " [required]"
		}
		if f.Env != "" {
			desc += fmt.Sprintf(" [env: %s]", f.Env)
		}
		fmt.Fprintf(w, "%-34s %s\n", left, desc)
	}
}
