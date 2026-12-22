// The layout decision against the tool: what app.Layout says must be what the command table
// does. A generated tool also fails here until somebody did the layout interview.
//
// Adapting the template: when this fails, read the message. Either the decision in
// internal/app/layout_choice.go is not complete, or the code does not agree with it.
package main

import (
	"testing"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/config"
)

func TestTheLayoutIsDecided(t *testing.T) {
	l := app.Layout
	if app.Template() {
		// The kit is the template: nobody decides its layout.
		l.DecidedBy = app.DecidedByAgent
	}
	for _, p := range l.Problems() {
		t.Errorf("layout: %s", p)
	}
	if t.Failed() {
		t.Log("do the layout interview (the skill's references/layout.md), then write the answers to internal/app/layout_choice.go")
	}
}

func TestTheToolAgreesWithTheLayout(t *testing.T) {
	l := app.Layout
	if has := cli.Table.Lookup("shell") != nil; has != l.Shell {
		t.Errorf("layout: Shell is %v, but the shell command registered is %v", l.Shell, has)
	}
	if got := cli.Bare(); got != l.Bare {
		t.Errorf("layout: Bare is %q, but a bare run opens %q", l.Bare, got)
	}
	if l.Bare != "" {
		c := cli.Table.Lookup(l.Bare)
		switch {
		case c == nil:
			t.Errorf("layout: Bare names %q, which is not a command", l.Bare)
		case !c.Interactive:
			t.Errorf("layout: Bare names %q, which is not Interactive: a bare run at a terminal opens a screen", l.Bare)
		}
	}
	// The setting for animation: its default is the decision, and a tool with no animation
	// does not have the setting.
	key, has := config.Lookup(app.AnimationSetting)
	switch l.Animation {
	case app.AnimationNone:
		if has {
			t.Errorf("layout: Animation is none, but the tool has the setting %s", app.AnimationSetting)
		}
	case app.AnimationOn, app.AnimationOff:
		if !has || key.Default != l.Animation {
			t.Errorf("layout: Animation is %s, but the default of the setting %s is %q: change it in internal/config/config.go",
				l.Animation, app.AnimationSetting, key.Default)
		}
	}
	switch l.Surface {
	case app.SurfaceHome, app.SurfaceDashboard:
		if l.Bare != "" && l.Bare != "shell" {
			t.Errorf("layout: Surface %s is a page of the shell, but a bare run opens %q", l.Surface, l.Bare)
		}
	case app.SurfaceView:
		if l.Bare == "shell" {
			t.Errorf("layout: Surface view, but a bare run opens the shell: name the command of the view in Bare, or leave it empty")
		}
		interactive := 0
		for _, c := range cli.Table.All() {
			if c.Interactive && c.Name != "shell" && c.Name != "setup" {
				interactive++
			}
		}
		if interactive == 0 {
			t.Errorf("layout: Surface view, but no command has a screen of its own (Interactive)")
		}
	case app.SurfaceNone:
		for _, c := range cli.Table.All() {
			if c.Interactive && c.Name != "setup" {
				t.Errorf("layout: Surface none, but %s takes the terminal (Interactive)", c.Name)
			}
		}
	}
}
