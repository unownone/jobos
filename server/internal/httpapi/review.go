package httpapi

import (
	"github.com/unownone/jobos/server/internal/store"
	"net/url"
	"strings"
	"time"
)

type brief struct {
	ProfileVersion   string `json:"profile_version"`
	City             string `json:"city"`
	Country          string `json:"country"`
	Days             int    `json:"days"`
	AllowUnpublished bool   `json:"allow_unpublished"`
	Requirements     string `json:"requirements"`
}
type evidence struct {
	Source       string    `json:"source"`
	Checked      time.Time `json:"checked_at"`
	Employer     string    `json:"employer"`
	Req          string    `json:"req_id"`
	Title        string    `json:"title"`
	Canonical    string    `json:"canonical_url"`
	Apply        string    `json:"apply_url"`
	ExpiresAt    string    `json:"expires_at"`
	Published    string    `json:"original_date"`
	FirstSeen    string    `json:"first_seen"`
	Repost       string    `json:"repost_date"`
	Quality      string    `json:"date_quality"`
	Check        string    `json:"apply_check"`
	Mode         string    `json:"mode"`
	Countries    []string  `json:"eligible_countries"`
	City         string    `json:"city"`
	Level        string    `json:"level"`
	Requirements string    `json:"requirements"`
	Experience   string    `json:"experience"`
	Availability string    `json:"availability"`
	Fit          string    `json:"fit"`
	Pay          string    `json:"pay_status"`
	Cash         string    `json:"guaranteed_cash"`
	Stock        string    `json:"vested_public_rsus"`
	Bonus        string    `json:"variable_bonus"`
	Options      string    `json:"illiquid_options"`
	Listed       string    `json:"large_public"`
}
type decision struct {
	Version  int      `json:"version"`
	Status   string   `json:"status"`
	Reason   string   `json:"reason"`
	Evidence evidence `json:"evidence"`
}

func review(b brief, e evidence, at time.Time) (string, string) {
	if e.Check == "closed" {
		return "closed_expired", "employer_closed"
	}
	if e.Fit == "no" || e.Experience == "no" || e.Availability == "no" {
		return "skipped", "requirements_mismatch"
	}
	d, err := time.Parse("2006-01-02", e.Published)
	if e.Quality != "original" || err != nil || d.After(at) {
		return "shortlisted", "original_date_unverified"
	}
	if d.Before(at.UTC().Truncate(24*time.Hour).AddDate(0, 0, -b.Days)) {
		return "skipped", "stale_original"
	}
	switch e.Mode {
	case "remote":
		if len(e.Countries) == 0 || contains(e.Countries, "unknown") {
			return "shortlisted", "eligibility_unknown"
		}
		if !contains(e.Countries, b.Country) && !contains(e.Countries, "worldwide") {
			return "skipped", "country_ineligible"
		}
	case "onsite", "hybrid":
		if e.City == "" || e.City == "unknown" {
			return "shortlisted", "city_unknown"
		}
		if !strings.EqualFold(e.City, b.City) {
			return "skipped", "city_mismatch"
		}
	default:
		return "shortlisted", "mode_unknown"
	}
	u, err := url.Parse(e.Apply)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || e.Check != "usable" {
		return "shortlisted", "application_unverified"
	}
	if e.Experience != "verified" {
		return "shortlisted", "experience_unverified"
	}
	if e.Availability != "verified" {
		return "shortlisted", "availability_unverified"
	}
	if e.Fit != "verified" || e.Requirements == "" || e.Requirements == "unknown" {
		return "shortlisted", "fit_unverified"
	}
	if e.Pay != "published" && !(e.Pay == "unpublished" && b.AllowUnpublished) {
		return "shortlisted", "pay_unverified"
	}
	return "apply_ready", "verified_fit"
}
func (e evidence) job(a string) store.Job {
	return store.Job{AccountID: a, ID: newID("job_"), Company: strings.TrimSpace(e.Employer), Title: strings.TrimSpace(e.Title), Location: e.City, ReqID: strings.TrimSpace(e.Req), URL: e.Canonical, ApplyURL: e.Apply, Remote: e.Mode, Pay: e.Cash, CreatedAt: now(), CreatedByRole: "discovery"}
}
