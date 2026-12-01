package card

import "testing"

func TestVersionChangesWithWhatDecidesAGameAndNothingElse(t *testing.T) {
	cat, err := Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	v := Version(cat)
	if len(v) != 12 || Version(cat) != v {
		t.Fatalf("version %q is not stable", v)
	}
	// a second load of the same files gives the same version
	again, _ := Load("../../data")
	if Version(again) != v {
		t.Error("the same data gave another version")
	}
	// a changed stat, a changed rule, and a card that is gone each change it
	id := "the-pig"
	was := *cat[id]
	atk := *cat[id].Attack + 1
	changed := was
	changed.Attack = &atk
	cat[id] = &changed
	if Version(cat) == v {
		t.Error("a changed ATK left the version alone")
	}
	modelled := was
	modelled.Modeled = !was.Modeled
	cat[id] = &modelled
	if Version(cat) == v {
		t.Error("a changed rule left the version alone")
	}
	delete(cat, id)
	if Version(cat) == v {
		t.Error("a removed card left the version alone")
	}
}

func TestTheAliasTableInTheDataIsValid(t *testing.T) {
	cat, err := Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAliases("../../data", cat); err != nil {
		t.Fatal(err)
	}
}

func TestAliasesMustPointAtRealCardsAndNeverHideOne(t *testing.T) {
	cat := Catalog{"new": {ID: "new"}, "other": {ID: "other"}}
	if err := (Aliases{"old": "new"}).Check(cat); err != nil {
		t.Error(err)
	}
	for name, a := range map[string]Aliases{
		"to nothing":       {"old": "missing"},
		"over a real card": {"other": "new"},
		"in a chain":       {"a": "b", "b": "new"},
	} {
		if err := a.Check(cat); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if a, err := LoadAliases(t.TempDir(), cat); err != nil || len(a) != 0 {
		t.Errorf("a missing file is no aliases: %v %v", a, err)
	}
}
