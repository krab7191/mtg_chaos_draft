package handlers

import (
	"regexp"
	"strings"
)

// Booster boxes ("displays") are tracked for the price trends page, next to
// single packs, so a box's price per pack can be compared with loose packs.

// boxKinds maps the pack type a box holds to its label. How many packs a
// box holds is never guessed: see verifiedBoxPacks.
var boxKinds = []struct{ word, label string }{
	{"collector", "Collector Booster Box"},
	{"jumpstart", "Jumpstart Booster Box"},
	{"set", "Set Booster Box"},
	{"play", "Play Booster Box"},
	{"draft", "Draft Booster Box"},
}

// notBoosterBox: displays of decks, theme boosters and the like, cases of
// several boxes ("Case", "MasterCase"), and foreign-language boxes, which
// are priced differently from the English box.
var notBoosterBox = regexp.MustCompile(`case\b|\b(theme|deck|decks|commander|starter|intro|tournament|planeswalker|battle|prerelease|beginner|gift|scene|secret|topper|bundle|sleeved|japanese|chinese|korean|german|french|italian|spanish|portuguese|russian)\b`)

// deriveBoxType says whether p is a booster box, and which kind.
func deriveBoxType(p msProduct) (label string, ok bool) {
	name := strings.ToLower(p.Name)
	typed := p.Type != nil && *p.Type == "boosterbox"
	looksLikeBox := strings.Contains(name, "booster box") || strings.Contains(name, "booster display")
	if !typed && !looksLikeBox {
		return "", false
	}
	if notBoosterBox.MatchString(name) {
		return "", false
	}

	w := words(name)
	for _, k := range boxKinds {
		if w[k.word] {
			return k.label, true
		}
	}
	return "Booster Box", true
}
