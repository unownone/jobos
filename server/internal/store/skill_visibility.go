package store

// SkillVisibleToAccount reports whether accountID may see this skill in a list.
// The caller's own rows are visible. Approved starter rows (account_id empty or
// "shared") are visible to every account. Another account's shared or local
// skill is not.
//
// Postgres ListSkillsFiltered and AccountCounts repeat this predicate in SQL.
func SkillVisibleToAccount(s Skill, accountID string) bool {
	if accountID != "" && s.AccountID == accountID {
		return true
	}
	return s.Scope == "shared" && s.Status == "approved" && (s.AccountID == "shared" || s.AccountID == "")
}
