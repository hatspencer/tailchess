package ui

// RestoreOnPanic hands the terminal back when a panic is on its way out, then lets it go on.
// Deferred first thing in main, and in any goroutine that draws:
//
//	defer ui.RestoreOnPanic()
//
// A panic runs deferred functions but not a dispatcher's signal path, so without it a crash in
// an effect or a live board leaves the cursor hidden, the input in character mode and the
// shell prompt in the theme's colours. A panic in another goroutine than main runs only that
// goroutine's defers, which is why the kit's own drawing goroutines defer it too.
func RestoreOnPanic() {
	if r := recover(); r != nil {
		ResetTerminal()
		panic(r)
	}
}
