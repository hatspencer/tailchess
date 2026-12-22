// Package board draws the chess board of tchess: pixel-art pieces in half blocks, and the
// animations of a game on top of them.
//
// It is pure rendering. Render is a function of a Scene and a size: the scene carries its own
// clock (Scene.Now), so the same scene is the same frame, byte for byte, and a row in which
// nothing moved keeps its string, which is what lets Bubble Tea skip it. Nothing here reads
// the time, starts a goroutine or knows about a program.
//
// A terminal cell is about twice as tall as it is wide, so a square of 2n by n cells looks
// square, and a half block gives it 2n by 2n pixels. Everything that is not a letter, the
// squares, pieces, highlights and particles, is painted into one buffer of such pixels, and a
// piece therefore glides one column or half a row at a time.
//
// The board survives every loss: on a small terminal the sprites become Unicode glyphs, with
// colour off the glyphs become letters (upper case is White) and every highlight a character,
// and with Scene.Still set each animation is replaced by its result.
package board
