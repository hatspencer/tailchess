package shell

import "tailchess/internal/kit/ui"

// Mark spells word in the header font, ui.Mark: three rows of equal display width, unstyled.
func Mark(word string) []string { return ui.Mark(word) }

// Spells reports whether every letter of word has a glyph, ui.Spells.
func Spells(word string) bool { return ui.Spells(word) }
