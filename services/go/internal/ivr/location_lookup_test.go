package ivr

import (
	"errors"
	"testing"
	"time"
)

// fakeLookupCodes stands in for the resolver with a fixed code table.
type fakeLookupCodes struct {
	locations map[string]ResolvedLocation
	numbers   map[string]string // "selector/number" to code
	postal    map[string]string // FSA to code
}

func (f fakeLookupCodes) Resolve(code string) (ResolvedLocation, error) {
	if location, ok := f.locations[code]; ok {
		return location, nil
	}
	return ResolvedLocation{}, errors.New("no weather location matched")
}

func (f fakeLookupCodes) helloWeatherCodeForProvinceNumber(province string, number string) (string, bool) {
	code, ok := f.numbers[province+"/"+number]
	return code, ok
}

func (f fakeLookupCodes) helloWeatherCodeForPostal(postal string) (string, bool) {
	code, ok := f.postal[postal[:3]]
	return code, ok
}

func testLocationLookup(t *testing.T) locationLookup {
	t.Helper()
	return locationLookup{
		index: testLocationSearchIndex(t),
		codes: fakeLookupCodes{
			locations: map[string]ResolvedLocation{
				"06040":  {Code: "06040", Source: "hello_weather", Name: "Saskatoon", Province: "SK"},
				"04001":  {Code: "04001", Source: "hello_weather", Name: "Regina", Province: "SK"},
				"843727": {Code: "843727", Source: "clc", Name: "Coded Place", Province: "MB"},
			},
			numbers: map[string]string{"6/40": "06040", "SK/40": "06040"},
			postal:  map[string]string{"S4P": "04001", "S0P": "04001"},
		},
	}
}

func keysFor(digits string) []lookupKey {
	keys := make([]lookupKey, 0, len(digits))
	at := time.Unix(0, 0)
	for index := 0; index < len(digits); index++ {
		keys = append(keys, lookupKey{Digit: digits[index], At: at})
		at = at.Add(time.Second)
	}
	return keys
}

func nationwideScope() lookupScope {
	return newLookupScope("en-CA", "", "", false)
}

func TestLookupKeypad(t *testing.T) {
	t.Parallel()
	lookup := testLocationLookup(t)
	tests := []struct {
		name         string
		digits       string
		selector     string
		wantKind     locationSearchDecisionKind
		wantCode     string
		wantSelector string
	}{
		{name: "full code", digits: "06040", wantKind: locationSearchAccept, wantCode: "06040"},
		{name: "province digit narrows", digits: "6", wantKind: locationLookupRegion, wantSelector: "6"},
		{name: "number inside chosen province", digits: "40", selector: "6", wantKind: locationSearchAccept, wantCode: "06040"},
		{name: "number inside regional line", digits: "40", selector: "SK", wantKind: locationSearchAccept, wantCode: "06040"},
		{name: "zero is geophysical nationwide", digits: "0", wantKind: locationLookupGeophysical},
		{name: "zero inside a region is not geophysical", digits: "0", selector: "SK", wantKind: locationSearchNoMatch},
		{name: "T9 spelling", digits: t9("saskatoon"), wantKind: locationSearchAccept, wantCode: "SK-40"},
		{name: "nothing", digits: "99999", wantKind: locationSearchNoMatch},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scope := newLookupScope("en-CA", test.selector, "", false)
			decision := lookup.Keypad(keysFor(test.digits), scope, 700*time.Millisecond)
			if decision.Kind != test.wantKind || decision.Selector != test.wantSelector {
				t.Fatalf("decision = %s selector %q, want %s selector %q", decision.Kind, decision.Selector, test.wantKind, test.wantSelector)
			}
			if test.wantCode != "" && decision.Matches[0].Target.Location.Code != test.wantCode {
				t.Fatalf("matched %#v, want code %s", decision.Matches[0].Target.Location, test.wantCode)
			}
		})
	}
}

func TestLookupKeypadCodeThatAlsoSpellsAPlaceOffersBoth(t *testing.T) {
	t.Parallel()
	decision := testLocationLookup(t).Keypad(keysFor(t9("thepas")), nationwideScope(), 700*time.Millisecond)
	if decision.Kind != locationSearchChoices || len(decision.Matches) != 2 {
		t.Fatalf("decision = %#v, want a choice between the code and the spelling", decision)
	}
	if decision.Matches[0].Method != locationSearchCode || decision.Matches[1].DisplayName != "The Pas" {
		t.Fatalf("choices = %q (%s), %q; want the code first", decision.Matches[0].DisplayName, decision.Matches[0].Method, decision.Matches[1].DisplayName)
	}
}

func TestLookupSpoken(t *testing.T) {
	t.Parallel()
	lookup := testLocationLookup(t)
	tests := []struct {
		name         string
		text         string
		wantKind     locationSearchDecisionKind
		wantCode     string
		wantSelector string
	}{
		{name: "spoken code is confirmed", text: "zero six zero four zero", wantKind: locationSearchConfirm, wantCode: "06040"},
		{name: "postal code", text: "My postal code is S four P one A one", wantKind: locationSearchConfirm, wantCode: "04001"},
		{name: "postal code as Parakeet writes it", text: "My postal code is S4P-1A1.", wantKind: locationSearchConfirm, wantCode: "04001"},
		{name: "postal code with a zero heard as O", text: "S O P", wantKind: locationSearchConfirm, wantCode: "04001"},
		{name: "place name", text: "Saskatoon", wantKind: locationSearchAccept, wantCode: "SK-40"},
		{name: "bare province narrows", text: "Saskatchewan", wantKind: locationLookupRegion, wantSelector: "SK"},
		{name: "province that is also a city", text: "Quebec", wantKind: locationSearchAccept, wantCode: "QC-1"},
		{name: "spoken province digit", text: "six", wantKind: locationLookupRegion, wantSelector: "6"},
		{name: "zero", text: "zero", wantKind: locationLookupGeophysical},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decision := lookup.Spoken(test.text, nationwideScope())
			if decision.Kind != test.wantKind || decision.Selector != test.wantSelector {
				t.Fatalf("decision = %s selector %q, want %s selector %q", decision.Kind, decision.Selector, test.wantKind, test.wantSelector)
			}
			if test.wantCode != "" && decision.Matches[0].Target.Location.Code != test.wantCode {
				t.Fatalf("matched %#v, want code %s", decision.Matches[0].Target.Location, test.wantCode)
			}
		})
	}
}

func TestCanadianPostalFSA(t *testing.T) {
	t.Parallel()
	tests := map[string]string{"S4P1A1": "S4P", "S4P": "S4P", "SOP": "S0P", "K1AOB1": "K1A"}
	for input, want := range tests {
		if got, ok := canadianPostalFSA(input); !ok || got != want {
			t.Errorf("canadianPostalFSA(%q) = %q, %t; want %q", input, got, ok, want)
		}
	}
	for _, input := range []string{"06040", "D4P", "S4P1A", "CYQR"} {
		if got, ok := canadianPostalFSA(input); ok {
			t.Errorf("canadianPostalFSA(%q) = %q, want rejection", input, got)
		}
	}
}
