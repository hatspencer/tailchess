// Package guide is a tool's user manual in the terminal: `tchess guide [topic]` renders the
// tool's own embedded Markdown with the kit's styles, lists its topics, prints one of them,
// pages a long one and opens the web copy.
//
// It is its own small renderer rather than a general Markdown library, so the manual looks
// like the rest of the tool's output and costs no dependency beyond Lip Gloss and x/ansi.
// Only the subset a manual needs is rendered: ATX headings, paragraphs (with hard breaks),
// nested and numbered lists and task boxes, fenced code, GFM tables with alignment, block
// quotes and alert blocks ([!NOTE], [!WARNING]…), links and images as labels, emphasis,
// inline code, rules and HTML comments (skipped). A mermaid diagram cannot be drawn in a
// terminal, so a flowchart's edges and a sequence diagram's messages are printed as lines of
// text and the full picture is left to --web.
//
// # Rules
//
//   - A manual is an H1 title and one H2 per topic. `guide <topic>` takes a number, or a name
//     matched exact, then prefix, then substring, case-insensitively; a heading inside a code
//     fence is never a topic.
//   - The manual is either one document (Options.Text) or one file per topic (Options.FS,
//     assembled by Load: each page's H1 becomes its topic). Order the files by name.
//   - Width: the terminal's, clamped to 60..110 columns so prose stays readable on a wide
//     window; 100 when the output is not a terminal. Tables shrink to fit and code hard-wraps.
//   - Colour off (NO_COLOR, --no-color, a pipe): plain text, every link's URL printed after its
//     label, so a manual piped to a file is still followable.
//   - Paging: only when stdout and stdin are both terminals and the text is taller than the
//     window, through $PAGER (a bare `less` gets -R when $LESS is unset), else `less -R`; a
//     pager that fails falls back to printing. NO_PAGER or TCHESS_NO_PAGER prints straight to
//     the terminal.
//   - --raw prints the Markdown as written, for a pipe or an editor.
//
// # Usage
//
// The pages live in docs/guide/*.md. go:embed cannot reach up a directory, so the embed
// sits in a Go file next to (or above) the docs directory:
//
//	// docs/docs.go
//	package docs
//
//	import "embed"
//
//	//go:embed guide/*.md
//	var Guide embed.FS
//
// and the guide command hands it over with whatever followed `guide` on the command line:
//
//	opts := guide.Options{FS: docs.Guide, WebURL: ""}
//	return guide.Run(os.Stdout, opts, args)
//
// guide.Details(opts) is the command's own help text.
package guide
