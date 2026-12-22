// Package docs holds the user guide, compiled into the binary so `tchess guide` works
// offline and always matches the build.
//
// Adapting the template: edit the pages in guide/. One file per topic, a numeric prefix for
// the order, each starting with a level-one heading (the topic's name).
package docs

import "embed"

// Guide is every guide page, read by cmd/guide.
//
//go:embed guide/*.md
var Guide embed.FS
