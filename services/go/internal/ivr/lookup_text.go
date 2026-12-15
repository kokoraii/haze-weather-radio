package ivr

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type locationSearchChoiceAction uint8

const (
	locationSearchChoiceWait locationSearchChoiceAction = iota
	locationSearchChoiceBack
	locationSearchChoiceAccept
)

func waitCapturedVoice(ctx context.Context, done <-chan capturedVoice) (capturedVoice, bool) {
	select {
	case <-ctx.Done():
		return capturedVoice{}, false
	case captured, ok := <-done:
		return captured, ok && len(captured.Samples) > 0
	}
}

// transcribeSearchAudio hands one captured utterance to haze-asr through the
// broker. The result's Code says why a failed request failed.
func (s *Service) transcribeSearchAudio(parent context.Context, captured capturedVoice, language string, region string) (asrResult, error) {
	requestID, err := newSearchRequestID()
	if err != nil {
		return asrResult{}, err
	}
	basename, err := writePrivateSearchWAV(s.cfg.searchSpoolDir(), requestID, captured.Samples)
	if err != nil {
		return asrResult{}, err
	}
	path := filepath.Join(s.cfg.searchSpoolDir(), basename)
	defer func() { _ = os.Remove(path) }()
	ctx, cancel := context.WithTimeout(parent, s.cfg.IVR.Search.ASRTimeout)
	defer cancel()
	result, err := s.bridge.Transcribe(ctx, requestID, basename, language, localizedRegionHint(language, region))
	if err != nil {
		s.recordASRFailure(result.Code)
		return result, err
	}
	if result.LatencyMS >= 0 {
		s.metrics.ASRLatencySamples.Add(1)
		s.metrics.ASRLatencyMS.Add(uint64(result.LatencyMS))
	}
	return result, nil
}

func (s *Service) recordASRFailure(code string) {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "busy":
		s.metrics.ASRBusy.Add(1)
	case "timeout":
		s.metrics.ASRTimeouts.Add(1)
	case "provider_unavailable":
		s.metrics.ASRUnavailable.Add(1)
	}
}

func localizedSearchLocation(match locationSearchMatch, language string) ResolvedLocation {
	location := match.Target.Location
	location.Name = match.DisplayName
	location.Language = fallbackText(language, location.Language)
	return location
}

func localizedRegionHint(language string, region string) string {
	regionName := searchRegionDisplayName(region)
	country := searchRegionCountry(region)
	if strings.HasPrefix(strings.ToLower(language), "fr") {
		if regionName == "" {
			return "Un nom de lieu météorologique au Canada ou aux États-Unis."
		}
		if country == "United States" {
			return fmt.Sprintf("Un nom de lieu en %s, aux États-Unis.", regionName)
		}
		return fmt.Sprintf("Un nom de lieu en %s, au Canada.", regionName)
	}
	if regionName == "" {
		return "A weather place name in Canada or the United States."
	}
	return fmt.Sprintf("A place name in %s, %s.", regionName, country)
}

func localizedConfirmPrompt(language string, name string, region string) string {
	location := localizedSearchDisplay(name, region)
	if strings.HasPrefix(strings.ToLower(language), "fr") {
		return fmt.Sprintf("Avez-vous dit %s? Appuyez sur 1 pour oui, ou 2 pour non.", location)
	}
	return fmt.Sprintf("Did you mean %s? Press 1 for yes, or 2 for no.", location)
}

func advanceLocationSearchChoice(current int, count int, digit string) (int, locationSearchChoiceAction) {
	if count <= 0 {
		return 0, locationSearchChoiceBack
	}
	if current < 0 || current >= count {
		current = 0
	}
	switch digit {
	case "1":
		return current, locationSearchChoiceBack
	case "2":
		return current, locationSearchChoiceAccept
	case "3":
		return (current + 1) % count, locationSearchChoiceWait
	default:
		return current, locationSearchChoiceWait
	}
}

func localizedAmbiguityPrompt(language string, match locationSearchMatch) string {
	location := localizedAmbiguityDisplay(language, match.DisplayName, match.Target.Location.Province)
	if strings.HasPrefix(strings.ToLower(language), "fr") {
		return fmt.Sprintf("%s. Appuyez sur 2 pour choisir ce lieu, sur 3 pour le lieu suivant, ou sur 1 pour revenir en arrière.", location)
	}
	return fmt.Sprintf("%s. Press 2 to choose this location, 3 for the next match, or 1 to go back.", location)
}

func localizedChoicePrompt(language string, matches []locationSearchMatch) string {
	if len(matches) == 0 {
		return ""
	}
	return localizedAmbiguityPrompt(language, matches[0])
}

func localizedAmbiguityDisplay(language string, name string, region string) string {
	name = strings.TrimSpace(name)
	region = localizedSearchRegionDisplayName(language, region)
	if region == "" {
		return name
	}
	return name + ", " + region
}

func localizedSearchRegionDisplayName(language string, region string) string {
	if !strings.HasPrefix(strings.ToLower(language), "fr") {
		return searchRegionDisplayName(region)
	}
	if name := frenchCanadianRegionDisplayNames[strings.ToUpper(strings.TrimSpace(region))]; name != "" {
		return name
	}
	return searchRegionDisplayName(region)
}

var frenchCanadianRegionDisplayNames = map[string]string{
	"AB": "Alberta",
	"BC": "Colombie-Britannique",
	"MB": "Manitoba",
	"NB": "Nouveau-Brunswick",
	"NL": "Terre-Neuve-et-Labrador",
	"NS": "Nouvelle-Écosse",
	"NT": "Territoires du Nord-Ouest",
	"NU": "Nunavut",
	"ON": "Ontario",
	"PE": "Île-du-Prince-Édouard",
	"QC": "Québec",
	"SK": "Saskatchewan",
	"YT": "Yukon",
}

func localizedSearchDisplay(name string, region string) string {
	name = strings.TrimSpace(name)
	region = searchRegionDisplayName(region)
	if region == "" {
		return name
	}
	return name + ", " + region
}

func searchRegionDisplayName(region string) string {
	region = strings.ToUpper(strings.TrimSpace(region))
	if region == "" {
		return ""
	}
	if name := provinceDisplayName(region); name != "" && !strings.EqualFold(name, region) {
		return name
	}
	best := ""
	for alias, code := range searchRegionAliases {
		if code == region && len(alias) > len(best) {
			best = alias
		}
	}
	if best == "" {
		return region
	}
	words := strings.Fields(best)
	for index, word := range words {
		if index > 0 && (word == "and" || word == "of") {
			continue
		}
		runes := []rune(word)
		runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
		words[index] = string(runes)
	}
	return strings.Join(words, " ")
}

func searchRegionCountry(region string) string {
	region = strings.ToUpper(strings.TrimSpace(region))
	for _, province := range helloWeatherProvinces() {
		if province.Code == region {
			return "Canada"
		}
	}
	return "United States"
}

func resetTimer(timer *time.Timer, duration time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(duration)
}
