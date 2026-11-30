package httpapi

import "github.com/unownone/jobos/server/internal/store"

func platformSkill(sk store.Skill) bool {
	return sk.Scope == "shared" && (sk.AccountID == "shared" || sk.AccountID == "")
}

func canSeeSkill(p principal, sk store.Skill) bool {
	if platformSkill(sk) {
		return sk.Status == "approved"
	}
	if p.AccountID == "" || sk.AccountID != p.AccountID {
		return false
	}
	if p.Role == "admin" || p.Role == "maintenance" {
		return true
	}
	if sk.Scope == "shared" {
		return sk.Status == "approved"
	}
	return p.UserID != "" && sk.OwnerID == p.UserID
}

// canEditSkill reports whether this principal may change the skill in place.
// A false result with an empty reason means the row must be treated as missing
// so another account cannot probe ids. Starter catalog rows are never edited
// in place; the caller forks a private copy.
func canEditSkill(p principal, sk store.Skill) (bool, string) {
	if platformSkill(sk) || sk.AccountID == "shared" || sk.AccountID == "" {
		return false, "starter skills are read-only; fork a private copy"
	}
	if p.AccountID == "" || sk.AccountID != p.AccountID {
		return false, ""
	}
	if sk.Scope != "shared" {
		if p.UserID != "" && sk.OwnerID == p.UserID {
			return true, ""
		}
		if p.Role == "admin" {
			return true, ""
		}
		return false, "not your skill"
	}
	if p.Role == "admin" || p.Role == "maintenance" {
		return true, ""
	}
	return false, "shared skills are maintainer-owned"
}

func canSeeRecording(p principal, rec store.Recording) bool {
	if p.AccountID == "" || rec.AccountID != p.AccountID {
		return false
	}
	if p.Role == "admin" || p.Role == "maintenance" {
		return true
	}
	return p.UserID != "" && rec.SubmitterID == p.UserID
}

func viewerSkillFilter(p principal, accountID string) store.SkillFilter {
	return store.SkillFilter{
		AccountID:    accountID,
		ViewerUserID: p.UserID,
		ViewerAdmin:  p.Role == "admin" || p.Role == "maintenance",
	}
}

func redactMCP(item store.MCP, accountID string) store.MCP {
	if item.AccountID != accountID {
		item.Auth = ""
	}
	return item
}
