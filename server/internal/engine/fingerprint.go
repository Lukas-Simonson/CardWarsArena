package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// Fingerprint is a short hash of the position of the game: the cards in every zone (the deck in order), the Landscapes,
// Creatures with their damage, tokens and what is under them, Buildings, Hit Points, whose turn it is and the Actions left.
// It leaves out uids and what only lasts within a turn. A recording keeps the fingerprint of where it ended, so that
// replaying it under other rules (a card that changed, a bug that was fixed) can say it ended somewhere else, instead of
// quietly showing another game.
func (g *Game) Fingerprint() string {
	st := &g.State
	ids := func(l []Instance, sorted bool) string {
		s := make([]string, len(l))
		for i, in := range l {
			s[i] = in.CardID
		}
		if sorted {
			sort.Strings(s)
		}
		return strings.Join(s, ",")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "phase %s active %d actions %d\n", st.Phase, st.Active, st.ActionsLeft)
	for p := range st.Players {
		pl := &st.Players[p]
		fmt.Fprintf(&b, "seat %d hp %d burn %d hero %s hand %s deck %s discard %s removed %s\n", p, pl.HP, pl.Burn, pl.Hero.CardID, ids(pl.Hand, true), ids(pl.Deck, false), ids(pl.Discard, true), ids(pl.Removed, true))
		for i, l := range pl.Lanes {
			fmt.Fprintf(&b, "lane %d.%d %s %v %v", p, i, l.Landscape, l.FaceDown, l.Frozen)
			for _, bd := range l.buildings() {
				fmt.Fprintf(&b, " building %s %s", bd.CardID, bd.Status)
			}
			if c := l.Creature; c != nil {
				fmt.Fprintf(&b, " creature %s dmg %d %s burn %d tokens %d gobbled %s under %s shielded %v", c.CardID, c.Damage, c.Status, c.Burn, c.Tokens, ids(c.Gobbled, true), ids(c.Under, true), c.Shielded)
			}
			b.WriteByte('\n')
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])[:12]
}
