package app

// Layout is the layout decision of this tool, from the layout interview. When the decision
// changes, change it here and make the code agree with it: layout_test.go compares them.
var Layout = LayoutChoice{
	Surface:   "view",
	Shell:     false,
	Bare:      "play",
	Wordmark:  "art",
	Animation: "on",
	Animated:  []string{"wordmark", "surface", "effects"},
	DecidedBy: "user",
}
