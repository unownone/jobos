package store

import "strings"

// sameRequisition reports whether an existing job is the same opening.
// Two nonempty apply URLs that differ stay distinct, even when company, title, and location match.
// The same apply URL is a duplicate. Name fallback applies only when at least one apply URL is empty.
// A listing URL matches only when the existing apply URL is empty.
func sameRequisition(existing Job, incomingApply, company, title, location string) bool {
	incomingApply = strings.TrimSpace(incomingApply)
	existingApply := strings.TrimSpace(existing.ApplyURL)
	if existingApply != "" && incomingApply != "" {
		return existingApply == incomingApply
	}
	if incomingApply != "" && existingApply == "" && strings.TrimSpace(existing.URL) == incomingApply {
		return true
	}
	if !strings.EqualFold(existing.Company, company) || !strings.EqualFold(existing.Title, title) || !strings.EqualFold(existing.Location, location) {
		return false
	}
	return existingApply == "" || incomingApply == ""
}

// SameOpening gives a known employer requisition precedence over URL aliases.
func SameOpening(a, b Job) bool {
	if a.ReqID != "" && b.ReqID != "" {
		return strings.EqualFold(a.Company, b.Company) && a.ReqID == b.ReqID
	}
	return sameRequisition(a, b.ApplyURL, b.Company, b.Title, b.Location)
}
