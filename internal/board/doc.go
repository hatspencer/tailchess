// Package board draws the chess board of tchess: shaded pieces on squares of wood, in block
// characters, and the animations of a game on top of them.
//
// It is pure rendering. Render is a function of a Scene and a size: the scene carries its own
// clock (Scene.Now), so the same scene is the same frame, byte for byte, and a row in which
// nothing moved keeps its string, which is what lets Bubble Tea skip it. Nothing here reads
// the time, starts a goroutine or knows about a program.
//
// A terminal cell is about twice as tall as it is wide, so a square of 2n by n cells looks
// square. Everything that is not a letter, the squares, pieces, highlights and particles, is
// painted into one buffer with 2 by 4 pixels for each cell, 4n by 4n for each square. The encoder
// (encode.go) then gives each cell the block character and the two colours that come closest to
// its pixels. Which characters it may use is Scene.Blocks.
//
// A piece is one drawing without a size (shapes.go). The rasteriser (raster.go) brings it to the
// size of a square once, with smooth edges and with light from the upper left, and a palette
// (theme.go) keeps it in its colours.
//
// The board survives every loss: with a palette of 256 or 16 colours each block has one flat
// colour and no edge is blended, on a small terminal the pieces become Unicode glyphs, with
// colour off the glyphs become letters (upper case is White) and every highlight a character,
// and with Scene.Still set each animation is replaced by its result.
package board
