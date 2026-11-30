package sources

import (
	"regexp"
	"strings"
)

func adaptGreenhouse(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "greenhouse"
	if when, ok := iso(m["first_published"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = firstStr(m, "absolute_url", "url")
	hit.ReqID = firstStr(m, "requisition_id", "req_id")
	if when, ok := iso(m["application_deadline"]); ok {
		hit.Deadline = when
	}
	if pay, ok := greenhousePay(m); ok {
		employerPay(&hit, pay)
	}
	return hit
}

func greenhousePay(m map[string]any) (string, bool) {
	rows, ok := m["pay_input_ranges"].([]any)
	if !ok {
		return "", false
	}
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		min, okMin := num(row["min_cents"])
		max, okMax := num(row["max_cents"])
		if !okMin || !okMax {
			continue
		}
		return rangePay(min/100, max/100, str(row, "currency_type"), ""), true
	}
	return "", false
}

func adaptLever(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "lever"
	if when, ok := leverCreated(m["createdAt"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = str(m, "applyUrl")
	hit.ListingURL = firstStr(m, "hostedUrl", "listing_url")
	setWorkplace(&hit, str(m, "workplaceType"))
	if cats := obj(m, "categories"); cats != nil {
		hit.EmploymentType = employmentOf(cats["commitment"])
	}
	if pay, ok := leverPay(obj(m, "salaryRange")); ok {
		employerPay(&hit, pay)
	}
	return hit
}

func leverPay(salary map[string]any) (string, bool) {
	if salary == nil {
		return "", false
	}
	min, okMin := firstNum(salary, "min", "min_amount")
	max, okMax := firstNum(salary, "max", "max_amount")
	if !okMin || !okMax {
		return "", false
	}
	return rangePay(min, max, firstStr(salary, "currency", "currency_code"), firstStr(salary, "interval", "period")), true
}

func adaptAshby(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "ashby"
	if when, ok := iso(m["publishedAt"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = str(m, "applyUrl")
	hit.ListingURL = str(m, "jobUrl")
	// workplaceType is the workplace. isRemote is not.
	setWorkplace(&hit, str(m, "workplaceType"))
	hit.EmploymentType = employmentOf(m["employmentType"])
	if pay, ok := ashbyPay(m); ok {
		employerPay(&hit, pay)
	}
	return hit
}

func ashbyPay(m map[string]any) (string, bool) {
	comp := obj(m, "compensation")
	if boolFalse(m, "shouldDisplayCompensationOnJobPostings") || boolFalse(comp, "shouldDisplayCompensationOnJobPostings") {
		return "", false
	}
	summary := str(m, "compensationTierSummary")
	if summary == "" && comp != nil {
		summary = str(comp, "compensationTierSummary")
	}
	if summary != "" {
		return summary, true
	}
	if pay, ok := ashbySalaryList(comp["summaryComponents"]); ok {
		return pay, true
	}
	if tiers, ok := comp["compensationTiers"].([]any); ok {
		for _, tier := range tiers {
			row, ok := tier.(map[string]any)
			if !ok {
				continue
			}
			if pay, ok := ashbySalaryList(row["components"]); ok {
				return pay, true
			}
		}
	}
	salary := obj(comp, "salary")
	if salary == nil {
		salary = obj(m, "salary")
	}
	min, okMin := firstNum(salary, "min", "minValue")
	max, okMax := firstNum(salary, "max", "maxValue")
	if !okMin || !okMax {
		return "", false
	}
	return rangePay(min, max, firstStr(salary, "currency", "currencyCode"), firstStr(salary, "interval", "period")), true
}

func ashbySalaryList(raw any) (string, bool) {
	rows, ok := raw.([]any)
	if !ok {
		return "", false
	}
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok || !strings.EqualFold(firstStr(row, "compensationType", "type"), "Salary") {
			continue
		}
		min, okMin := firstNum(row, "min", "minValue")
		max, okMax := firstNum(row, "max", "maxValue")
		if !okMin || !okMax {
			continue
		}
		return rangePay(min, max, firstStr(row, "currency", "currencyCode"), firstStr(row, "interval", "period")), true
	}
	return "", false
}

func adaptRemotive(m map[string]any) Hit {
	hit := blank()
	if when, ok := iso(m["publication_date"]); ok {
		hit.BoardPublishedAt = when
		hit.DateQuality = "board_publication"
	}
	hit.EmploymentType = employmentOf(m["job_type"])
	hit.ListingURL = str(m, "url")
	hit.URL = hit.ListingURL
	employerPay(&hit, str(m, "salary"))
	return hit
}

func adaptHimalayas(m map[string]any) Hit {
	hit := blank()
	// pubDate is last updated. It is not a publish time and not a board clock.
	if str(m, "pubDate") != "" {
		hit.DateQuality = "last_updated"
	}
	hit.EmploymentType = employmentOf(m["employmentType"])
	hit.ListingURL = str(m, "applicationLink")
	employer := firstStr(m, "employerUrl", "employer_url")
	if employer != "" && employer != hit.ListingURL {
		hit.URL = employer
	}
	if when, ok := iso(m["expiryDate"]); ok {
		hit.Deadline = when
	}
	min, okMin := firstNum(m, "minSalary", "min")
	max, okMax := firstNum(m, "maxSalary", "max")
	if okMin && okMax && (min != 0 || max != 0) {
		// Keep salaryPeriod. Do not annualize a monthly or hourly range.
		employerPay(&hit, rangePay(min, max, firstStr(m, "salaryCurrency", "currency"), firstStr(m, "salaryPeriod", "salary_period")))
	}
	return hit
}

func adaptRemoteOK(m map[string]any) Hit {
	hit := blank()
	if remoteOKLegal(m) {
		return hit
	}
	if when, ok := epochSeconds(m["epoch"]); ok {
		hit.BoardPublishedAt = when
		hit.DateQuality = "board_publication"
	} else if when, ok := iso(m["date"]); ok {
		hit.BoardPublishedAt = when
		hit.DateQuality = "board_publication"
	}
	hit.URL = str(m, "apply_url")
	hit.ListingURL = str(m, "url")
	return hit
}

func remoteOKLegal(m map[string]any) bool {
	legal, ok := m["legal"].(string)
	if !ok || strings.TrimSpace(legal) == "" {
		return false
	}
	return str(m, "id") == "" && str(m, "position") == ""
}

func adaptWorkable(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "workable"
	if when, ok := firstISO(m, "published", "published_on"); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	if loc := obj(m, "location"); loc != nil {
		setWorkplace(&hit, str(loc, "workplace"))
	}
	hit.URL = firstStr(m, "application_url", "url")
	hit.EmploymentType = employmentOf(m["employment_type"])
	return hit
}

func adaptSmartRecruiters(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "smartrecruiters"
	if when, ok := iso(m["releasedDate"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = str(m, "applyUrl")
	hit.ListingURL = str(m, "postingUrl")
	// ref is the detail API URL. refNumber is the requisition id.
	hit.ReqID = str(m, "refNumber")
	if kind := obj(m, "typeOfEmployment"); kind != nil {
		hit.EmploymentType = employmentOf(firstNonEmpty(str(kind, "label"), str(kind, "id")))
	} else {
		hit.EmploymentType = employmentOf(m["typeOfEmployment"])
	}
	return hit
}

func adaptRecruitee(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "recruitee"
	if when, ok := iso(m["published_at"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = str(m, "careers_apply_url")
	hit.EmploymentType = employmentOf(m["employment_type_code"])
	if salary := obj(m, "salary"); salary != nil {
		min, okMin := firstNum(salary, "min", "min_salary")
		max, okMax := firstNum(salary, "max", "max_salary")
		if okMin && okMax {
			employerPay(&hit, rangePay(min, max, firstStr(salary, "currency", "currency_code"), firstStr(salary, "period", "unit")))
		}
	} else {
		employerPay(&hit, str(m, "salary"))
	}
	return hit
}

func adaptTeamtailor(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "teamtailor"
	if when, ok := iso(m["date_published"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	if posting := obj(m, "_jobposting"); posting != nil && strings.EqualFold(str(posting, "jobLocationType"), "TELECOMMUTE") {
		hit.Workplace = "remote"
	} else {
		setWorkplace(&hit, str(m, "remoteStatus"))
	}
	hit.URL = str(m, "url")
	return hit
}

func adaptPinpoint(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "pinpoint"
	if when, ok := iso(m["published_at"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = str(m, "url")
	hit.EmploymentType = employmentOf(m["employment_type"])
	setWorkplace(&hit, firstStr(m, "workplace_type", "workplace"))
	if when, ok := firstISO(m, "deadline_at", "deadline_on"); ok {
		hit.Deadline = when
	}
	employerPay(&hit, str(m, "compensation"))
	return hit
}

func adaptGem(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "gem"
	if when, ok := iso(m["first_published_at"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = firstStr(m, "apply_url", "absolute_url", "url")
	return hit
}

func adaptDover(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "other"
	// The public list is metadata and has no posted date. Do not invent one.
	hit.URL = firstStr(m, "url", "apply_url", "absolute_url")
	hit.EmploymentType = employmentOf(m["employment_type"])
	return hit
}

func adaptBreezy(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "breezy"
	if when, ok := iso(m["published_date"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	if loc := obj(m, "location"); loc != nil {
		if remote, ok := loc["is_remote"].(bool); ok && remote {
			hit.Workplace = "remote"
		}
	}
	if kind := obj(m, "type"); kind != nil {
		hit.EmploymentType = employmentOf(kind["name"])
	}
	hit.URL = firstStr(m, "url", "apply_url")
	return hit
}

func adaptPersonio(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "personio"
	if when, ok := iso(m["createdAt"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = firstStr(m, "url", "jobUrl", "apply_url")
	if hit.URL == "" {
		id := str(m, "id")
		host := str(m, "host")
		if host == "" {
			if tenant := str(m, "tenant"); tenant != "" {
				host = tenant + ".jobs.personio.de"
			}
		}
		if host != "" && id != "" {
			hit.URL = "https://" + host + "/job/" + id
		}
	}
	hit.EmploymentType = employmentOf(firstPresent(m, "employmentType", "schedule"))
	return hit
}

func firstPresent(m map[string]any, keys ...string) any {
	for _, key := range keys {
		if _, ok := m[key]; ok {
			return m[key]
		}
	}
	return nil
}

func adaptBambooHR(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "bamboohr"
	if when, ok := iso(m["datePosted"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.EmploymentType = employmentOf(m["employmentStatusLabel"])
	if label := workplaceLabel(str(m, "locationType")); label != "" {
		hit.Workplace = label
	} else if remote, ok := m["isRemote"].(bool); ok && remote {
		hit.Workplace = "remote"
	}
	hit.URL = firstStr(m, "url", "apply_url")
	return hit
}

func adaptRippling(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "rippling"
	if when, ok := iso(m["createdOn"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = str(m, "url")
	return hit
}

func adaptEightfold(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "eightfold"
	if when, ok := epochSeconds(m["t_create"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = firstStr(m, "canonicalPositionUrl", "positionUrl")
	return hit
}

func adaptWorkday(m map[string]any) Hit {
	hit := blank()
	hit.ATS = "workday"
	posted := str(m, "postedOn")
	info := obj(m, "jobPostingInfo")
	if info != nil {
		hit.ReqID = str(info, "jobReqId")
		if posted == "" {
			posted = str(info, "postedOn")
		}
		hit.URL = firstStr(info, "externalUrl", "url")
	}
	if posted != "" {
		// postedOn is relative text. Do not invent an ISO time from "30+ days".
		hit.DateQuality = "relative_text"
	}
	if hit.URL == "" {
		hit.URL = firstStr(m, "externalUrl", "url")
	}
	return hit
}

func adaptFourDayWeek(m map[string]any) Hit {
	hit := blank()
	if when, ok := firstISO(m, "employer_published_at", "first_published"); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	} else if when, ok := firstISO(m, "published_at", "date", "pubDate", "created_at"); ok {
		hit.BoardPublishedAt = when
		hit.DateQuality = "board_publication"
	}
	hit.ListingURL = firstStr(m, "url", "listing_url")
	hit.URL = firstStr(m, "apply_url", "applicationUrl")
	if hit.URL == "" {
		hit.URL = hit.ListingURL
	}
	hit.EmploymentType = employmentOf(m["employment_type"])
	setWorkplace(&hit, str(m, "workplace"))
	return hit
}

func adaptJobicy(m map[string]any) Hit {
	hit := blank()
	if when, ok := iso(m["pubDate"]); ok {
		hit.BoardPublishedAt = when
		hit.DateQuality = "board_publication"
	}
	canonical := str(m, "url")
	hit.URL = canonical
	hit.ListingURL = canonical
	hit.EmploymentType = employmentOf(m["jobType"])
	currency := str(m, "salaryCurrency")
	min, okMin := num(m["salaryMin"])
	max, okMax := num(m["salaryMax"])
	if okMin && okMax && (min != 0 || max != 0) {
		employerPay(&hit, rangePay(min, max, currency, str(m, "salaryPeriod")))
	} else {
		annualMin, okAnnualMin := num(m["annualSalaryMin"])
		annualMax, okAnnualMax := num(m["annualSalaryMax"])
		if okAnnualMin && okAnnualMax && annualMin > 0 && annualMax > 0 {
			employerPay(&hit, rangePay(annualMin, annualMax, currency, "year"))
		}
	}
	return hit
}

var toApplyURL = regexp.MustCompile(`(?i)to apply\b[\s\S]{0,240}?(https?://[^\s<"'\\]+)`)

func adaptWeWorkRemotely(m map[string]any) Hit {
	hit := blank()
	if when, ok := iso(m["pubDate"]); ok {
		hit.BoardPublishedAt = when
		hit.DateQuality = "board_publication"
	}
	hit.ListingURL = firstStr(m, "link", "url")
	if found := toApplyURL.FindStringSubmatch(firstStr(m, "description", "content")); len(found) == 2 {
		hit.URL = strings.TrimRight(found[1], ".,)")
	}
	return hit
}

func adaptIndeed(m map[string]any) Hit {
	hit := blank()
	if when, ok := firstISO(m, "datePublished", "postedDate"); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = firstStr(m, "applyUrl", "apply_url", "url", "link")
	hit.ListingURL = firstStr(m, "jobUrl", "viewUrl", "url")
	return hit
}

func adaptLinkedIn(m map[string]any) Hit {
	hit := blank()
	if when, ok := iso(m["posted_at"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	} else if str(m, "posted_text") != "" || str(m, "date") != "" {
		hit.DateQuality = "relative_text"
	}
	hit.URL = firstStr(m, "apply_url", "applyUrl")
	hit.ListingURL = firstStr(m, "url", "listing_url")
	return hit
}

func adaptHiringCafe(m map[string]any) Hit {
	hit := blank()
	// applied_count is Hiring Cafe users, not the employer's applicants. Leave it out.
	hit.URL = firstStr(m, "apply_url", "applyUrl")
	hit.ListingURL = firstStr(m, "url", "listing_url")
	return hit
}

func adaptWeekday(m map[string]any) Hit {
	hit := blank()
	hit.URL = firstStr(m, "directJobLink", "apply_url")
	hit.ListingURL = firstStr(m, "url", "listing_url")
	return hit
}

func adaptDice(m map[string]any) Hit {
	hit := blank()
	if when, ok := iso(m["postedDate"]); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	hit.URL = firstStr(m, "detailsPageUrl", "url")
	hit.ListingURL = hit.URL
	return hit
}

func adaptReed(m map[string]any) Hit {
	hit := blank()
	if when, ok := firstISO(m, "date", "datePosted"); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	if when, ok := iso(m["expirationDate"]); ok {
		hit.Deadline = when
	}
	hit.URL = firstStr(m, "jobUrl", "url")
	if pay, ok := reedPay(m); ok {
		employerPay(&hit, pay)
	}
	return hit
}

func reedPay(m map[string]any) (string, bool) {
	currency := firstStr(m, "currency", "salaryCurrency")
	period := firstStr(m, "salaryType", "salaryPeriod", "period")
	min, okMin := firstNum(m, "minimumSalary", "minSalary")
	max, okMax := firstNum(m, "maximumSalary", "maxSalary")
	if okMin && okMax && (min != 0 || max != 0) {
		return rangePay(min, max, currency, period), true
	}
	ymin, okYMin := firstNum(m, "yearlyMinimumSalary")
	ymax, okYMax := firstNum(m, "yearlyMaximumSalary")
	if !okYMin || !okYMax || (ymin == 0 && ymax == 0) {
		return "", false
	}
	if period == "" {
		period = "year"
	}
	return rangePay(ymin, ymax, currency, period), true
}

func adaptUSAJobs(m map[string]any) Hit {
	desc := obj(m, "MatchedObjectDescriptor")
	if desc == nil {
		desc = m
	}
	hit := blank()
	hit.ATS = "other"
	if when, ok := firstISO(desc, "PublicationStartDate", "publicationStartDate"); ok {
		hit.PostedAt = when
		hit.DateQuality = "employer_publish"
	}
	if when, ok := firstISO(desc, "ApplicationCloseDate", "applicationCloseDate"); ok {
		hit.Deadline = when
	}
	hit.ListingURL = firstStr(desc, "PositionURI", "url")
	hit.URL = firstURL(desc, "ApplyURI")
	if hit.URL == "" {
		hit.URL = firstStr(desc, "PositionURI", "url")
	}
	hit.ReqID = firstStr(desc, "PositionID", "req_id")
	return hit
}

func adaptWorkingNomads(m map[string]any) Hit {
	hit := blank()
	if when, ok := iso(m["pub_date"]); ok {
		hit.BoardPublishedAt = when
		hit.DateQuality = "board_publication"
	}
	only := firstStr(m, "url", "link")
	hit.URL = only
	hit.ListingURL = only
	hit.EmploymentType = employmentOf(m["category"])
	return hit
}
