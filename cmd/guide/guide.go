// Package guidecmd is `tchess guide`: the user manual, compiled into the binary from
// docs/guide, rendered for the terminal and paged when it is long.
//
// Adapting the template: edit the pages in docs/guide. Set WebURL when the manual is also
// published, which adds `guide --web` and points diagrams at the drawn version.
package guidecmd

import (
	"strings"

	"tailchess/docs"
	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/guide"
)

// options is the manual. WebURL is empty: there is no published copy to send anyone to.
var options = guide.Options{FS: docs.Guide, Name: app.Identity.Name, Title: app.DisplayName + " guide"}

func init() {
	cli.Register(cli.Command{
		Name:    "guide",
		Summary: "Read the manual in the terminal",
		Pos:     []cli.Arg{{Name: "topic", Optional: true, Values: topics}},
		Flags: []cli.Flag{
			{Long: "list", Short: "l", Help: "The topics, numbered"},
			{Long: "raw", Help: "The Markdown as written"},
		},
		Details: guide.Details(options),
		Group:   cli.GroupStart,
		Order:   30,
		Run:     run,
	})
}

// topics completes the topic argument: the names in lower case with hyphens for spaces, one
// word each for the shell, which guide matches back to "Getting started".
func topics() []string {
	text, err := guide.Load(options.FS, options.Title)
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range guide.Topics(text) {
		out = append(out, strings.ReplaceAll(strings.ToLower(t), " ", "-"))
	}
	return out
}

func run(ctx *app.Context, args []string) int {
	if err := guide.Run(ctx.Stdout, options, args); err != nil {
		return ctx.Fail(app.Errorf(app.CodeUsage, app.ExitUsage, "%v", err))
	}
	return app.ExitOK
}
