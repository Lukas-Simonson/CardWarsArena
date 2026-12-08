package card

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// Version is a short fingerprint of everything in the card data that decides how a game plays: every card (its text,
// costs and stats) and every card's modelled rules. A scenario or a recording made with one version and loaded with
// another may play out differently, so they carry it, and a mismatch is a warning. It does not depend on how the files
// are laid out or formatted, only on what they say. See docs/scenario.md.
func Version(cat Catalog) string {
	ids := make([]string, 0, len(cat))
	for id := range cat {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	h := sha256.New()
	for _, id := range ids {
		c := cat[id]
		b, _ := json.Marshal(c)
		e, _ := json.Marshal(c.Effects)
		fmt.Fprintf(h, "%s\n%s\n%s\n%v\n", id, b, e, c.Modeled)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// Aliases maps the id a card used to have to the id it has now, so a scenario written before a card was renamed still
// loads. It lives in data/aliases.json (a JSON object, old id to new id) and starts empty: add an entry when a card's id
// changes (the id is the slug of its name, so correcting a name changes it).
type Aliases map[string]string

// LoadAliases reads root/aliases.json, which may be absent (no aliases). Every entry must point at a card that exists,
// must not be the id of a card that exists (an alias never hides a real card), and must not point at another alias.
func LoadAliases(root string, cat Catalog) (Aliases, error) {
	b, err := os.ReadFile(filepath.Join(root, "aliases.json"))
	if os.IsNotExist(err) {
		return Aliases{}, nil
	}
	if err != nil {
		return nil, err
	}
	var a Aliases
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("card: aliases.json: %w", err)
	}
	return a, a.Check(cat)
}

// Check says what is wrong with an alias table, or nil.
func (a Aliases) Check(cat Catalog) error {
	for old, now := range a {
		switch {
		case cat[now] == nil:
			return fmt.Errorf("card: alias %q points at %q, which is not a card", old, now)
		case cat[old] != nil:
			return fmt.Errorf("card: alias %q is the id of a card that exists", old)
		case a[now] != "":
			return fmt.Errorf("card: alias %q points at %q, which is itself an alias", old, now)
		}
	}
	return nil
}
