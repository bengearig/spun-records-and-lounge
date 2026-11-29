package costs

import (
	"strings"
	"testing"
)

const selfFundedYAML = `levels:
  - id: pilot
    name: Pilot
    self_funded: true
    reserve_months: {low: 1, expected: 1, high: 1}
  - id: base
    name: Base
    reserve_months: {low: 1, expected: 1, high: 2}
  - id: plus
    name: Plus
    reserve_months: {low: 0, expected: 1, high: 1}
categories:
  - {id: a, name: Alpha}
  - {id: b, name: Beta}
items:
  - {id: a1, category: a, level: base, name: A one, low: 100, expected: 200, high: 300, status: estimate}
  - {id: a2, category: a, level: plus, name: A two, low: 50, expected: 60, high: 70, status: estimate, owner_input: true}
  - {id: b1, category: b, level: base, name: B one, low: 1000.50, expected: 1500, high: 2000, status: estimate}
  - {id: p1, category: a, level: pilot, name: P one, low: 10, expected: 20, high: 30, status: estimate}
  - {id: p2, category: b, level: pilot, name: P two, low: 5, expected: 5, high: 5, status: estimate}
monthly:
  - {id: m1, level: base, name: M one, low: 10, expected: 20, high: 30, status: estimate}
  - {id: m2, level: plus, name: M two, low: 5, expected: 5, high: 5, status: estimate}
  - {id: pm, level: pilot, name: P month, low: 100, expected: 100, high: 100, status: estimate}
`

func loadSelfFunded(t *testing.T) *Data {
	t.Helper()
	d, err := Load(writeFile(t, t.TempDir(), "costs.yaml", selfFundedYAML))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSelfFundedTotals(t *testing.T) {
	tot, err := loadSelfFunded(t).Totals()
	if err != nil {
		t.Fatal(err)
	}
	checkRange(t, "Alpha", tot.Categories[0].Range, rng(t, "150", "260", "370"))
	checkRange(t, "Beta", tot.Categories[1].Range, rng(t, "1000.50", "1500", "2000"))

	pilot, base, plus := tot.Levels[0], tot.Levels[1], tot.Levels[2]
	checkRange(t, "Pilot Items", pilot.Items, rng(t, "15", "25", "35"))
	checkRange(t, "Pilot Monthly", pilot.Monthly, rng(t, "100", "100", "100"))
	if want := (ReserveMonths{1, 1, 1}); pilot.ReserveMonths != want {
		t.Errorf("Pilot ReserveMonths = %+v, want %+v", pilot.ReserveMonths, want)
	}
	checkRange(t, "Pilot Reserve", pilot.Reserve, rng(t, "100", "100", "100"))
	checkRange(t, "Pilot Goal", pilot.Goal, rng(t, "115", "125", "135"))
	checkRange(t, "Pilot Adds", pilot.Adds, rng(t, "115", "125", "135"))
	if !pilot.SelfFunded || base.SelfFunded || plus.SelfFunded {
		t.Errorf("SelfFunded flags = %v %v %v, want true false false", pilot.SelfFunded, base.SelfFunded, plus.SelfFunded)
	}

	checkRange(t, "Base Items", base.Items, rng(t, "1100.50", "1700", "2300"))
	checkRange(t, "Base Reserve", base.Reserve, rng(t, "10", "20", "60"))
	checkRange(t, "Base Goal", base.Goal, rng(t, "1110.50", "1720", "2360"))
	checkRange(t, "Base Adds", base.Adds, rng(t, "1110.50", "1720", "2360"))
	checkRange(t, "Plus Items", plus.Items, rng(t, "50", "60", "70"))
	checkRange(t, "Plus Reserve", plus.Reserve, rng(t, "15", "50", "105"))
	checkRange(t, "Plus Goal", plus.Goal, rng(t, "1165.50", "1810", "2475"))
	checkRange(t, "Plus Adds", plus.Adds, rng(t, "55", "90", "115"))

	checkRange(t, "Startup", tot.Startup, rng(t, "1150.50", "1760", "2370"))
	checkRange(t, "Monthly", tot.Monthly, rng(t, "15", "25", "35"))
	checkRange(t, "Reserve", tot.Reserve, rng(t, "15", "50", "105"))
	checkRange(t, "Total", tot.Total, rng(t, "1165.50", "1810", "2475"))
	checkRange(t, "SelfFunded", tot.SelfFunded, rng(t, "115", "125", "135"))
}

func TestSelfFundedItemReserveMonths(t *testing.T) {
	d := loadSelfFunded(t)
	for id, want := range map[string]ReserveMonths{
		"m1": {1, 2, 3},
		"pm": {1, 1, 1},
	} {
		it, ok := d.Item(id)
		if !ok {
			t.Fatalf("item %q missing", id)
		}
		if got := d.ItemReserveMonths(it); got != want {
			t.Errorf("%s months = %+v, want %+v", id, got, want)
		}
	}
}

func TestSelfFundedErrors(t *testing.T) {
	const rm = "reserve_months: {pilot: {low: 1, expected: 1, high: 1}}"
	cases := []struct {
		name, body, want string
	}{
		{"after funded", strings.Replace(selfFundedYAML, "  - id: plus\n    name: Plus\n", "  - id: plus\n    name: Plus\n    self_funded: true\n", 1), `level "plus": self-funded levels must come before`},
		{"no funded level", strings.NewReplacer("  - id: base\n    name: Base\n", "  - id: base\n    name: Base\n    self_funded: true\n", "  - id: plus\n    name: Plus\n", "  - id: plus\n    name: Plus\n    self_funded: true\n").Replace(selfFundedYAML), `level "plus": at least one level must not be self-funded`},
		{"monthly names self-funded", strings.Replace(selfFundedYAML, "name: M one,", "name: M one, "+rm+",", 1), `item "m1": reserve_months names self-funded level "pilot"`},
		{"pilot item with reserve_months", strings.Replace(selfFundedYAML, "name: P month,", "name: P month, "+rm+",", 1), `item "pm": reserve_months is not allowed at self-funded level "pilot"`},
	}
	dir := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFile(t, dir, "costs.yaml", tc.body)
			_, err := Load(path)
			if err == nil {
				t.Fatal("Load succeeded; want error")
			}
			if !strings.HasPrefix(err.Error(), path+": ") {
				t.Errorf("error %q does not start with the path", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q lacks %q", err, tc.want)
			}
		})
	}
}

func TestSelfFundedAddedSqft(t *testing.T) {
	body := strings.Replace(selfFundedYAML, "    name: Base\n", "    name: Base\n    sqft: 1000\n", 1)
	body = strings.Replace(body, "    name: Plus\n", "    name: Plus\n    sqft: 1600\n", 1)
	body += "  - {id: sq-base, level: base, name: Sq base, status: estimate, lines: [{quantity: level.base.added_sqft, unit_price: 1}]}\n" +
		"  - {id: sq-plus, level: plus, name: Sq plus, status: estimate, lines: [{quantity: level.plus.added_sqft, unit_price: 1}]}\n"
	d, err := Load(writeFile(t, t.TempDir(), "costs.yaml", body))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"sq-base": "1000", "sq-plus": "600"} {
		it, _ := d.Item(id)
		if it.Expected != mustMoney(t, want) {
			t.Errorf("%s = %v, want %s", id, it.Expected, want)
		}
	}
}

func sfRow(name, low, exp, high string) string {
	return `<tr><td>` + name + `</td><td class="num">` + low + `</td><td class="num">` + exp + `</td><td class="num">` + high + `</td></tr>`
}

func TestBlockSelfFunded(t *testing.T) {
	render := func(body string) string { return renderBlock(t, selfFundedYAML, body) }

	html := render("categories")
	if !strings.HasSuffix(strings.TrimSpace(strings.SplitN(html, "</tbody>", 2)[0]),
		sfRow("Total to raise", "$1,165.50", "$1,810", "$2,475")+"\n"+sfRow("Pilot (self-funded)", "$115", "$125", "$135")) {
		t.Errorf("categories = %q, want Pilot (self-funded) row after Total to raise", html)
	}

	html = render("items")
	for _, n := range []string{"A one", "A two", "B one"} {
		if !strings.Contains(html, "<td>"+n+"</td>") {
			t.Errorf("items lacks %s: %q", n, html)
		}
	}
	for _, n := range []string{"P one", "P two"} {
		if strings.Contains(html, n) {
			t.Errorf("items has %s: %q", n, html)
		}
	}

	html = render("items level=pilot")
	if rowCount(html) != 2 || strings.Index(html, "P one") > strings.Index(html, "P two") || !strings.Contains(html, "P one") {
		t.Errorf("items level=pilot = %q, want P one then P two", html)
	}

	html = render("reserve")
	if strings.Contains(html, "P month") || !strings.Contains(html, "M one") || !strings.Contains(html, "M two") {
		t.Errorf("reserve = %q, want M one and M two only", html)
	}
	wantRows(t, html, `<tr><td>Monthly total</td><td></td><td></td><td class="num">$15</td><td class="num">$25</td><td class="num">$35</td></tr>`)

	for _, kind := range []string{"goals", "adds"} {
		html = render(kind)
		if rowCount(html) != 2 || strings.Contains(html, "Pilot") || !strings.Contains(html, "<td>Base</td>") || !strings.Contains(html, "<td>Plus</td>") {
			t.Errorf("%s = %q, want Base and Plus rows only", kind, html)
		}
	}

	html = render("level id=pilot")
	st := func(name, low, exp, high string) string {
		return strings.Replace(sfRow(name, low, exp, high), "</tr>", "<td>estimate</td></tr>", 1)
	}
	tot := func(name, low, exp, high string) string {
		return strings.Replace(sfRow(name, low, exp, high), "</tr>", "<td></td></tr>", 1)
	}
	want := "<tbody>\n" +
		st("P one", "$10", "$20", "$30") + "\n" +
		st("P two", "$5", "$5", "$5") + "\n" +
		tot("Items subtotal", "$15", "$25", "$35") + "\n" +
		tot("Monthly costs (per month)", "$100", "$100", "$100") + "\n" +
		tot("Reserve", "$100", "$100", "$100") + "\n" +
		tot("Total (self-funded)", "$115", "$125", "$135") + "\n</tbody>"
	if !strings.Contains(html, want) {
		t.Errorf("level id=pilot = %q, want containing %q", html, want)
	}
}

func TestInlineSelfFunded(t *testing.T) {
	for md, want := range map[string]string{
		"{{costs:level.pilot}}":         "$115 to $135",
		"{{costs:selffunded.expected}}": "$125",
		"{{costs:total}}":               "$1,165.50 to $2,475",
	} {
		docs, err := assemble(t, selfFundedYAML, md+"\n")
		if err != nil {
			t.Fatalf("%s: %v", md, err)
		}
		if !strings.Contains(docs[0].HTML, want) {
			t.Errorf("%s = %q, want containing %q", md, docs[0].HTML, want)
		}
	}
	_, err := assemble(t, selfFundedYAML, "{{costs:goal.pilot}}\n")
	if err == nil || !strings.Contains(err.Error(), "self-funded") || !strings.Contains(err.Error(), "level.pilot") {
		t.Errorf("goal.pilot error = %v, want self-funded error pointing to level.pilot", err)
	}
}
