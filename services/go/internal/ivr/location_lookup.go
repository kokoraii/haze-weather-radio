package ivr

import (
	"regexp"
	"strings"
	"time"
)

// The unified location lookup accepts every way a caller can name a location
// from one prompt, typed or spoken: Hello Weather codes (full, or a province
// digit plus a location number), CLC, forecast, NWS and station codes,
// Canadian postal codes, a province or state on its own, and place names
// spelled with T9 or multitap or said aloud. This file holds the pure
// interpretation rules; lookup_flow.go drives a call through them.

const (
	// locationLookupRegion narrows the next attempt to Decision.Selector.
	locationLookupRegion locationSearchDecisionKind = "region"
	// locationLookupGeophysical asks for the NOAA Geophysical Alert Message.
	locationLookupGeophysical locationSearchDecisionKind = "geophysical"

	locationSearchCode locationSearchMethod = "code"
)

var canadianFSAPattern = regexp.MustCompile(`^[ABCEGHJKLMNPRSTVXY][0-9][ABCEGHJKLMNPRSTVWXYZ]$`)

// lookupCodes resolves explicit location codes. *Resolver implements it.
type lookupCodes interface {
	Resolve(code string) (ResolvedLocation, error)
	helloWeatherCodeForProvinceNumber(province string, number string) (string, bool)
	helloWeatherCodeForPostal(postal string) (string, bool)
}

// lookupScope narrows one lookup attempt. Selector is a Hello Weather province
// digit ("6") or a province or state code ("SK") picked by the caller's line
// or earlier in the call; it is empty for a nationwide lookup.
type lookupScope struct {
	Selector string
	Search   locationSearchContext
}

// newLookupScope builds the scope for a selector. The caller's own province
// stays a soft ranking hint and never filters, unlike a chosen region.
func newLookupScope(language string, selector string, callerProvince string, callerHintEnabled bool) lookupScope {
	search := locationSearchContext{Language: language}
	if region := lookupSearchRegion(selector); region != "" {
		search.Region = region
		search.ExplicitRegion = true
	} else if callerHintEnabled {
		search.Region = searchRegionFromSelector(callerProvince)
	}
	return lookupScope{Selector: strings.TrimSpace(selector), Search: search}
}

// lookupSearchRegion maps a selector to the single region that name search
// filters on. Multi-province digits such as 1 (Atlantic) have none.
func lookupSearchRegion(selector string) string {
	if region := searchRegionFromSelector(selector); region != "" {
		return region
	}
	selector = strings.ToUpper(strings.TrimSpace(selector))
	for _, region := range searchRegionAliases {
		if region == selector {
			return region
		}
	}
	return ""
}

// lookupKey is one keypad digit and when it arrived; multitap spelling needs
// the timing.
type lookupKey struct {
	Digit byte
	At    time.Time
}

func lookupDigits(keys []lookupKey) string {
	digits := make([]byte, 0, len(keys))
	for _, key := range keys {
		digits = append(digits, key.Digit)
	}
	return string(digits)
}

type locationLookup struct {
	codes lookupCodes
	index *locationSearchIndex
}

// Keypad interprets the digits a caller typed. A valid code wins, then a lone
// province digit narrows the region, and anything else is read as a T9 or
// multitap spelling.
func (l locationLookup) Keypad(keys []lookupKey, scope lookupScope, multitapWindow time.Duration) locationSearchDecision {
	digits := lookupDigits(keys)
	if digits == "" {
		return locationSearchDecision{Kind: locationSearchNoMatch}
	}
	if digits == "0" && scope.Selector == "" {
		return locationSearchDecision{Kind: locationLookupGeophysical}
	}
	keypad := newLocationSearchKeypad(multitapWindow)
	for _, key := range keys {
		keypad.Feed(string(key.Digit), key.At)
	}
	if match, ok := l.codeMatch(digits, scope); ok {
		// 0 and 1 never appear inside a spelled word, so only codes made of
		// letter keys can also be a T9 spelling of a place.
		if strings.ContainsAny(digits, "01") {
			return locationSearchDecision{Kind: locationSearchAccept, Matches: []locationSearchMatch{match}}
		}
		return codeOrSpelling(match, l.index.SearchKeypad(keypad, scope.Search))
	}
	if scope.Selector == "" && isProvinceDigit(digits) {
		return locationSearchDecision{Kind: locationLookupRegion, Selector: digits}
	}
	return decideLocationSearch(l.index.SearchKeypad(keypad, scope.Search), scope.Search)
}

// Spoken interprets a transcript. Spelled codes are always confirmed, since a
// misheard digit can still form a different valid code.
func (l locationLookup) Spoken(text string, scope lookupScope) locationSearchDecision {
	if code, ok := spokenLocationCode(text); ok {
		if code == "0" && scope.Selector == "" {
			return locationSearchDecision{Kind: locationLookupGeophysical}
		}
		if match, ok := l.spokenCodeMatch(code, scope); ok {
			return locationSearchDecision{Kind: locationSearchConfirm, Matches: []locationSearchMatch{match}}
		}
		if scope.Selector == "" && isProvinceDigit(code) {
			return locationSearchDecision{Kind: locationLookupRegion, Selector: code}
		}
	}
	matches := l.index.SearchVoice(text, scope.Search)
	if scope.Selector == "" && (len(matches) == 0 || !matches[0].Exact) {
		// A bare "Saskatchewan" narrows the search, but "Quebec" still finds
		// Québec City because an exact place name wins.
		if region := spokenRegion(text); region != "" {
			return locationSearchDecision{Kind: locationLookupRegion, Selector: region}
		}
	}
	return decideLocationSearch(matches, scope.Search)
}

func (l locationLookup) spokenCodeMatch(code string, scope lookupScope) (locationSearchMatch, bool) {
	if postal, ok := canadianPostalFSA(code); ok {
		helloCode, found := l.codes.helloWeatherCodeForPostal(postal)
		if !found {
			return locationSearchMatch{}, false
		}
		return l.codeMatch(helloCode, lookupScope{})
	}
	return l.codeMatch(code, scope)
}

// codeMatch resolves an explicit code. Inside a region a short number is
// first read as that region's Hello Weather location number.
func (l locationLookup) codeMatch(code string, scope lookupScope) (locationSearchMatch, bool) {
	candidates := make([]string, 0, 2)
	if scope.Selector != "" {
		if helloCode, ok := l.codes.helloWeatherCodeForProvinceNumber(scope.Selector, code); ok {
			candidates = append(candidates, helloCode)
		}
	}
	candidates = append(candidates, code)
	for _, candidate := range candidates {
		location, err := l.codes.Resolve(candidate)
		if err != nil {
			continue
		}
		return locationSearchMatch{
			Target:      locationSearchTarget{Key: canonicalSearchTargetKey(location), Location: location},
			DisplayName: location.Name,
			Method:      locationSearchCode,
			Score:       1,
			Exact:       true,
		}, true
	}
	return locationSearchMatch{}, false
}

// codeOrSpelling accepts a typed code unless the same keys also spell a place
// name exactly, in which case the caller chooses between them.
func codeOrSpelling(code locationSearchMatch, spelled []locationSearchMatch) locationSearchDecision {
	choices := []locationSearchMatch{code}
	for _, match := range spelled {
		if match.Exact && match.Target.Key != code.Target.Key {
			choices = append(choices, match)
		}
	}
	if len(choices) == 1 {
		return locationSearchDecision{Kind: locationSearchAccept, Matches: choices}
	}
	return locationSearchDecision{Kind: locationSearchChoices, Matches: choices}
}

// canadianPostalFSA reads a full postal code or a forward sortation area,
// fixing the letter O that speech recognition writes for a spoken zero.
func canadianPostalFSA(code string) (string, bool) {
	if len(code) != 3 && len(code) != 6 {
		return "", false
	}
	chars := []byte(strings.ToUpper(code))
	for index := 1; index < len(chars); index += 2 {
		if chars[index] == 'O' {
			chars[index] = '0'
		}
	}
	postal := string(chars)
	if len(postal) == 6 && !canadianPostalPattern.MatchString(postal) {
		return "", false
	}
	fsa := postal[:3]
	return fsa, canadianFSAPattern.MatchString(fsa)
}

// spokenRegion matches a transcript that names only a province or state.
func spokenRegion(text string) string {
	return searchRegionAliases[normalizeLocationSearchText(text, true)]
}

// lookupRegionName is how prompts say a selector, in the caller's language.
func lookupRegionName(language string, selector string) string {
	if isProvinceDigit(selector) {
		return provinceDigitDisplayName(selector)
	}
	return localizedSearchRegionDisplayName(language, selector)
}
