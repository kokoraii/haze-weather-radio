package ivr

import "testing"

func TestSpokenLocationCode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		text string
		want string
	}{
		{text: "three oh six", want: "306"},
		{text: "Three hundred and six.", want: "306"},
		{text: "trois cent six", want: "306"},
		{text: "zéro six zéro quatre zéro", want: "06040"},
		{text: "cero seis cero cuatro cero", want: "06040"},
		{text: "06040", want: "06040"},
		{text: "double six zero four zero", want: "66040"},
		{text: "twenty one", want: "21"},
		{text: "soixante-dix-sept", want: "77"},
		{text: "quatre-vingt-dix-neuf", want: "99"},
		{text: "S4P 1A1", want: "S4P1A1"},
		{text: "My postal code is S four P one A one.", want: "S4P1A1"},
		{text: "Charlie Yankee Quebec Romeo", want: "CYQR"},
		{text: "CYQR", want: "CYQR"},
		{text: "x-ray", want: "X"},
		// Verbatim Parakeet TDT v3 transcripts of synthesized speech.
		{text: "306", want: "306"},
		{text: "My postal code is S4P-1A1.", want: "S4P1A1"},
		{text: "CY QR.", want: "CYQR"},
	}
	for _, test := range tests {
		got, ok := spokenLocationCode(test.text)
		if !ok || got != test.want {
			t.Errorf("spokenLocationCode(%q) = %q, %t; want %q", test.text, got, ok, test.want)
		}
	}
}

func TestSpokenLocationCodeLeavesPlaceNamesAlone(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Regina",
		"One Hundred Mile House",
		"Seven Persons",
		"weather for Saskatoon",
		"my postal code is",
		"one two three four five six seven eight nine one two three four",
	} {
		if got, ok := spokenLocationCode(text); ok {
			t.Errorf("spokenLocationCode(%q) = %q, want no code", text, got)
		}
	}
}
