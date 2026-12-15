package ivr

import (
	"strconv"
	"strings"
)

// maxSpokenCodeLength bounds what a transcript may spell. Real location codes
// top out at 6 or 7 characters, so anything much longer is speech, not a code.
const maxSpokenCodeLength = 12

// spokenLocationCode turns a transcript that spells a code, such as
// "three oh six", "S four P one A one", "double six zero four zero" or
// "Charlie Yankee Quebec Romeo", into the characters it spells ("306",
// "S4P1A1", "66040", "CYQR"). It reports false as soon as a word is not part
// of a code, so place names fall through to name search untouched.
func spokenLocationCode(text string) (string, bool) {
	words := strings.Fields(normalizeLocationSearchText(text, false))
	if code, ok := spellSpokenCode(words); ok {
		return code, true
	}
	// A short letter run, such as "CYQR", "YXE" or "CY QR" as recognizers
	// often group it, is a station ID. One that resolves to nothing still
	// falls through to name search.
	joined := strings.Join(words, "")
	if isASCIILetters(joined) && len(joined) >= 2 && len(joined) <= 4 {
		return strings.ToUpper(joined), true
	}
	return "", false
}

// spellSpokenCode joins the code characters of every word, failing on the
// first word that is neither a code character nor filler.
func spellSpokenCode(words []string) (string, bool) {
	var out strings.Builder
	for index := 0; index < len(words); index++ {
		word := words[index]
		if repeat := spokenRepeatWords[word]; repeat > 0 && index+1 < len(words) {
			if symbol, consumed, ok := spokenCodeSymbol(words[index+1:]); ok && len(symbol) == 1 {
				out.WriteString(strings.Repeat(symbol, repeat))
				index += consumed
				continue
			}
		}
		if symbol, consumed, ok := spokenCodeSymbol(words[index:]); ok {
			out.WriteString(symbol)
			index += consumed - 1
			continue
		}
		if spokenCodeFiller[word] {
			continue
		}
		return "", false
	}
	code := out.String()
	return code, code != "" && len(code) <= maxSpokenCodeLength
}

// spokenCodeSymbol reads the code characters at the start of words and
// reports how many words they used.
func spokenCodeSymbol(words []string) (string, int, bool) {
	word := words[0]
	if word == "x" && len(words) > 1 && words[1] == "ray" {
		return "X", 2, true
	}
	if isASCIIAlnum(word) && (len(word) == 1 || containsASCIIDigit(word)) {
		return strings.ToUpper(word), 1, true
	}
	if letter, ok := phoneticLetters[word]; ok {
		return letter, 1, true
	}
	return spokenNumber(words)
}

// spokenNumber reads one spoken number, up to the hundreds, as digits.
func spokenNumber(words []string) (string, int, bool) {
	if hundredWords[words[0]] {
		return spokenHundreds("1", words, 1)
	}
	value, consumed, ok := spokenBelowHundred(words)
	if !ok {
		return "", 0, false
	}
	if len(value) == 1 && consumed < len(words) && hundredWords[words[consumed]] {
		return spokenHundreds(value, words, consumed+1)
	}
	return value, consumed, true
}

// spokenHundreds completes "three hundred six" as "306" and "trois cent" as
// "300" once the hundreds digit and the hundred word have been read.
func spokenHundreds(hundreds string, words []string, consumed int) (string, int, bool) {
	rest := words[consumed:]
	if len(rest) > 1 && rest[0] == "and" {
		rest = rest[1:]
		consumed++
	}
	if len(rest) > 0 {
		if tail, used, ok := spokenBelowHundred(rest); ok {
			if len(tail) == 1 {
				tail = "0" + tail
			}
			return hundreds + tail, consumed + used, true
		}
	}
	return hundreds + "00", consumed, true
}

// spokenBelowHundred reads 0 to 99, including the French "dix-sept",
// "soixante-dix" and "quatre-vingt-dix" forms.
func spokenBelowHundred(words []string) (string, int, bool) {
	word := words[0]
	tens, consumed := 0, 0
	switch {
	case word == "quatre" && len(words) > 1 && (words[1] == "vingt" || words[1] == "vingts"):
		tens, consumed = 8, 2
	case tensWords[word] > 0:
		tens, consumed = tensWords[word], 1
	}
	if tens > 0 {
		rest := words[consumed:]
		if len(rest) > 1 && (rest[0] == "et" || rest[0] == "and") && unitWords[rest[1]] == 1 {
			return strconv.Itoa(tens*10 + 1), consumed + 2, true
		}
		if len(rest) > 0 {
			if unit, ok := unitWords[rest[0]]; ok && unit > 0 {
				return strconv.Itoa(tens*10 + unit), consumed + 1, true
			}
			// French counts 70-79 and 90-99 as sixty or eighty plus a teen.
			if teen, used, ok := spokenTeen(rest); ok && (tens == 6 || tens == 8) {
				return strconv.Itoa(tens*10 + teen), consumed + used, true
			}
		}
		return strconv.Itoa(tens * 10), consumed, true
	}
	if teen, used, ok := spokenTeen(words); ok {
		return strconv.Itoa(teen), used, true
	}
	if unit, ok := unitWords[word]; ok {
		return strconv.Itoa(unit), 1, true
	}
	return "", 0, false
}

// spokenTeen reads 10 to 19, joining the French and Spanish "dix-sept" form.
func spokenTeen(words []string) (int, int, bool) {
	teen, ok := teenWords[words[0]]
	if !ok {
		return 0, 0, false
	}
	if teen == 10 && len(words) > 1 && (words[0] == "dix" || words[0] == "diez") {
		if unit := unitWords[words[1]]; unit >= 7 {
			return 10 + unit, 2, true
		}
	}
	return teen, 1, true
}

func isASCIIAlnum(word string) bool {
	for index := 0; index < len(word); index++ {
		char := word[index]
		if !(char >= '0' && char <= '9' || char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z') {
			return false
		}
	}
	return word != ""
}

func isASCIILetters(word string) bool {
	return isASCIIAlnum(word) && !containsASCIIDigit(word)
}

func containsASCIIDigit(word string) bool {
	return strings.ContainsAny(word, "0123456789")
}

// Number words in English, French and Spanish, the IVR's caller languages.
// Text arrives accent-folded, so "zéro" is "zero".
var unitWords = map[string]int{
	"zero": 0, "oh": 0, "cero": 0,
	"one": 1, "un": 1, "une": 1, "uno": 1, "una": 1,
	"two": 2, "deux": 2, "dos": 2,
	"three": 3, "trois": 3, "tres": 3,
	"four": 4, "quatre": 4, "cuatro": 4,
	"five": 5, "cinq": 5, "cinco": 5,
	"six": 6, "seis": 6,
	"seven": 7, "sept": 7, "siete": 7,
	"eight": 8, "huit": 8, "ocho": 8,
	"nine": 9, "neuf": 9, "nueve": 9,
}

var teenWords = map[string]int{
	"ten": 10, "dix": 10, "diez": 10,
	"eleven": 11, "onze": 11, "once": 11,
	"twelve": 12, "douze": 12, "doce": 12,
	"thirteen": 13, "treize": 13, "trece": 13,
	"fourteen": 14, "quatorze": 14, "catorce": 14,
	"fifteen": 15, "quinze": 15, "quince": 15,
	"sixteen": 16, "seize": 16, "dieciseis": 16,
	"seventeen": 17, "diecisiete": 17,
	"eighteen": 18, "dieciocho": 18,
	"nineteen": 19, "diecinueve": 19,
}

var tensWords = map[string]int{
	"twenty": 2, "vingt": 2, "veinte": 2,
	"thirty": 3, "trente": 3, "treinta": 3,
	"forty": 4, "quarante": 4, "cuarenta": 4,
	"fifty": 5, "cinquante": 5, "cincuenta": 5,
	"sixty": 6, "soixante": 6, "sesenta": 6,
	"seventy": 7, "setenta": 7,
	"eighty": 8, "ochenta": 8,
	"ninety": 9, "noventa": 9,
}

var hundredWords = map[string]bool{"hundred": true, "cent": true, "cents": true, "cien": true, "ciento": true}

var spokenRepeatWords = map[string]int{"double": 2, "triple": 3, "doble": 2}

// phoneticLetters covers the NATO alphabet callers use to spell station IDs
// and postal codes.
var phoneticLetters = map[string]string{
	"alpha": "A", "alfa": "A", "bravo": "B", "charlie": "C", "delta": "D", "echo": "E",
	"foxtrot": "F", "golf": "G", "hotel": "H", "india": "I", "juliet": "J", "juliett": "J",
	"kilo": "K", "lima": "L", "mike": "M", "november": "N", "oscar": "O", "papa": "P",
	"quebec": "Q", "romeo": "R", "sierra": "S", "tango": "T", "uniform": "U", "victor": "V",
	"whiskey": "W", "whisky": "W", "xray": "X", "yankee": "Y", "zulu": "Z",
}

// spokenCodeFiller words carry no code characters, as in "my postal code is".
// They never make a transcript code-like on their own.
var spokenCodeFiller = map[string]bool{
	"code": true, "codes": true, "location": true, "postal": true, "zip": true, "number": true,
	"station": true, "area": true, "is": true, "my": true, "the": true, "it": true, "please": true,
	"and": true, "dash": true, "hyphen": true, "space": true,
	"mon": true, "ma": true, "le": true, "la": true, "de": true, "du": true, "est": true, "et": true,
	"numero": true, "postale": true, "tiret": true, "espace": true,
	"codigo": true, "mi": true, "es": true, "el": true,
}
