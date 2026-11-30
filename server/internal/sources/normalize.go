// Package sources turns one public job payload into the shared hit.
// It does not fetch, and it does not guess a publish time.
package sources

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Hit is the one shape every working source returns.
// PostedAt is set only when DateQuality is employer_publish.
type Hit struct {
	PostedAt         string `json:"posted_at"`
	DateQuality      string `json:"date_quality"`
	BoardPublishedAt string `json:"board_published_at,omitempty"`
	EmploymentType   string `json:"employment_type"`
	Workplace        string `json:"workplace"`
	SalaryPresent    bool   `json:"salary_present"`
	Pay              string `json:"pay,omitempty"`
	URL              string `json:"url,omitempty"`
	ListingURL       string `json:"listing_url,omitempty"`
	ATS              string `json:"ats,omitempty"`
	ReqID            string `json:"req_id,omitempty"`
	Deadline         string `json:"deadline,omitempty"`
}

// Normalize maps source plus one job object to a Hit.
// An unknown source, or a date this package will not interpret, returns
// date_quality unknown and an empty posted_at. Invalid JSON is an error.
func Normalize(source string, rawJSON []byte) (Hit, error) {
	if len(strings.TrimSpace(string(rawJSON))) == 0 {
		return blank(), fmt.Errorf("raw json is empty")
	}
	var raw any
	if err := json.Unmarshal(rawJSON, &raw); err != nil {
		return blank(), fmt.Errorf("raw json: %w", err)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return blank(), fmt.Errorf("raw json must be one job object")
	}
	hit := adapt(strings.ToLower(strings.TrimSpace(source)), obj)
	return finish(hit), nil
}

func blank() Hit {
	return Hit{DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown"}
}

func finish(hit Hit) Hit {
	if hit.DateQuality == "" {
		hit.DateQuality = "unknown"
	}
	if hit.EmploymentType == "" {
		hit.EmploymentType = "unknown"
	}
	if hit.Workplace == "" {
		hit.Workplace = "unknown"
	}
	if hit.DateQuality != "employer_publish" {
		hit.PostedAt = ""
	}
	if hit.DateQuality == "employer_publish" && hit.PostedAt == "" {
		hit.DateQuality = "unknown"
	}
	if strings.Contains(strings.ToLower(hit.Pay), "est.") {
		hit.SalaryPresent = false
	}
	if hit.ATS == "" {
		hit.ATS = atsFromURL(firstNonEmpty(hit.URL, hit.ListingURL))
	}
	if hit.ATS == "" && (hit.URL != "" || hit.ListingURL != "") {
		hit.ATS = "other"
	}
	return hit
}

func adapt(source string, m map[string]any) Hit {
	switch source {
	case "greenhouse", "greenhouse_detail":
		return adaptGreenhouse(m)
	case "lever", "lever_posting":
		return adaptLever(m)
	case "ashby", "ashby_posting":
		return adaptAshby(m)
	case "remotive":
		return adaptRemotive(m)
	case "himalayas":
		return adaptHimalayas(m)
	case "remoteok":
		return adaptRemoteOK(m)
	case "workable":
		return adaptWorkable(m)
	case "smartrecruiters", "smartrecruiters_detail":
		return adaptSmartRecruiters(m)
	case "recruitee":
		return adaptRecruitee(m)
	case "teamtailor":
		return adaptTeamtailor(m)
	case "pinpoint":
		return adaptPinpoint(m)
	case "gem":
		return adaptGem(m)
	case "dover":
		return adaptDover(m)
	case "breezy":
		return adaptBreezy(m)
	case "personio":
		return adaptPersonio(m)
	case "bamboohr", "bamboohr_detail":
		return adaptBambooHR(m)
	case "rippling", "rippling_detail":
		return adaptRippling(m)
	case "eightfold":
		return adaptEightfold(m)
	case "workday", "workday_list":
		return adaptWorkday(m)
	case "fourdayweek", "4dayweek":
		return adaptFourDayWeek(m)
	case "jobicy":
		return adaptJobicy(m)
	case "weworkremotely", "wwr":
		return adaptWeWorkRemotely(m)
	case "workingnomads", "working_nomads":
		return adaptWorkingNomads(m)
	case "indeed":
		return adaptIndeed(m)
	case "linkedin":
		return adaptLinkedIn(m)
	case "hiringcafe":
		return adaptHiringCafe(m)
	case "weekday":
		return adaptWeekday(m)
	case "dice":
		return adaptDice(m)
	case "reed":
		return adaptReed(m)
	case "usajobs":
		return adaptUSAJobs(m)
	default:
		return blank()
	}
}

func atsFromURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case strings.Contains(host, "greenhouse.io"):
		return "greenhouse"
	case strings.Contains(host, "lever.co"):
		return "lever"
	case strings.Contains(host, "ashbyhq.com"):
		return "ashby"
	case strings.Contains(host, "myworkdayjobs.com"), strings.Contains(host, "myworkday.com"):
		return "workday"
	case strings.Contains(host, "workable.com"):
		return "workable"
	case strings.Contains(host, "smartrecruiters.com"):
		return "smartrecruiters"
	case strings.Contains(host, "recruitee.com"):
		return "recruitee"
	case strings.Contains(host, "teamtailor."):
		return "teamtailor"
	case strings.Contains(host, "pinpointhq.com"):
		return "pinpoint"
	case strings.Contains(host, "gem.com"):
		return "gem"
	case strings.Contains(host, "breezy.hr"):
		return "breezy"
	case strings.Contains(host, "personio.de"), strings.Contains(host, "personio.com"):
		return "personio"
	case strings.Contains(host, "bamboohr.com"):
		return "bamboohr"
	case strings.Contains(host, "rippling.com"):
		return "rippling"
	case strings.Contains(host, "eightfold.ai"):
		return "eightfold"
	default:
		return ""
	}
}
