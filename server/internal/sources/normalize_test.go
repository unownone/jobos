package sources

import (
	"strings"
	"testing"
)

func TestNormalizeFixtures(t *testing.T) {
	cases := []struct {
		name    string
		source  string
		raw     string
		want    Hit
		payHas  string
		payMiss string
	}{
		{
			name:   "greenhouse detail publish time",
			source: "greenhouse_detail",
			raw: `{
				"id": 1,
				"first_published": "2026-11-02T15:04:05Z",
				"updated_at": "2026-11-20T00:00:00Z",
				"absolute_url": "https://boards.greenhouse.io/acme/jobs/1",
				"requisition_id": "GH-1",
				"application_deadline": "2026-12-01T00:00:00Z",
				"pay_input_ranges": [{"min_cents": 10000000, "max_cents": 15000000, "currency_type": "USD"}]
			}`,
			want: Hit{
				PostedAt: "2026-11-02T15:04:05Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown", SalaryPresent: true,
				Pay: "100000-150000 USD", URL: "https://boards.greenhouse.io/acme/jobs/1",
				ATS: "greenhouse", ReqID: "GH-1", Deadline: "2026-12-01T00:00:00Z",
			},
		},
		{
			name:   "greenhouse updated_at is not posted_at",
			source: "greenhouse_detail",
			raw:    `{"updated_at":"2026-11-20T00:00:00Z","absolute_url":"https://boards.greenhouse.io/acme/jobs/2"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://boards.greenhouse.io/acme/jobs/2", ATS: "greenhouse",
			},
		},
		{
			name:   "lever 13 digit createdAt",
			source: "lever_posting",
			raw: `{
				"createdAt": 1732924800000,
				"workplaceType": "on-site",
				"applyUrl": "https://jobs.lever.co/acme/abc/apply",
				"hostedUrl": "https://jobs.lever.co/acme/abc",
				"categories": {"commitment": "Full-time"},
				"salaryRange": {"min": 100000, "max": 140000, "currency": "USD", "interval": "per-year-salary"}
			}`,
			want: Hit{
				PostedAt: "2024-11-30T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "Full-time", Workplace: "on-site",
				SalaryPresent: true, Pay: "100000-140000 USD / per-year-salary",
				URL: "https://jobs.lever.co/acme/abc/apply", ListingURL: "https://jobs.lever.co/acme/abc", ATS: "lever",
			},
		},
		{
			name:   "lever other integer stays unknown",
			source: "lever_posting",
			raw:    `{"createdAt": 1732924800, "applyUrl": "https://jobs.lever.co/acme/abc/apply", "workplaceType": "hybrid"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "hybrid",
				URL: "https://jobs.lever.co/acme/abc/apply", ATS: "lever",
			},
		},
		{
			name:   "ashby publishedAt and opted-in pay",
			source: "ashby_posting",
			raw: `{
				"publishedAt": "2026-11-03T00:00:00Z",
				"applyUrl": "https://jobs.ashbyhq.com/acme/1/application",
				"jobUrl": "https://jobs.ashbyhq.com/acme/1",
				"workplaceType": "Remote",
				"isRemote": false,
				"employmentType": "FullTime",
				"compensationTierSummary": "120000-150000 USD",
				"shouldDisplayCompensationOnJobPostings": true
			}`,
			want: Hit{
				PostedAt: "2026-11-03T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "FullTime", Workplace: "remote", SalaryPresent: true,
				Pay: "120000-150000 USD", URL: "https://jobs.ashbyhq.com/acme/1/application",
				ListingURL: "https://jobs.ashbyhq.com/acme/1", ATS: "ashby",
			},
		},
		{
			name:   "ashby isRemote is not the workplace and hidden pay stays off",
			source: "ashby_posting",
			raw: `{
				"publishedAt": "2026-11-03T00:00:00Z",
				"isRemote": true,
				"shouldDisplayCompensationOnJobPostings": false,
				"compensationTierSummary": "120000-150000 USD",
				"applyUrl": "https://jobs.ashbyhq.com/acme/2/application"
			}`,
			want: Hit{
				PostedAt: "2026-11-03T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://jobs.ashbyhq.com/acme/2/application", ATS: "ashby",
			},
		},
		{
			name:   "ashby summary components when the summary string is absent",
			source: "ashby_posting",
			raw: `{
				"publishedAt": "2026-11-03T00:00:00Z",
				"applyUrl": "https://jobs.ashbyhq.com/acme/3/application",
				"compensation": {
					"summaryComponents": [
						{"compensationType": "EquityPercentage", "minValue": 1, "maxValue": 2, "interval": "NONE"},
						{"compensationType": "Salary", "minValue": 120000, "maxValue": 150000, "currencyCode": "USD", "interval": "1 YEAR"}
					],
					"compensationTiers": [
						{"components": [
							{"compensationType": "Salary", "minValue": 1, "maxValue": 2, "currencyCode": "EUR", "interval": "1 MONTH"}
						]}
					]
				}
			}`,
			want: Hit{
				PostedAt: "2026-11-03T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown", SalaryPresent: true,
				Pay: "120000-150000 USD / 1 YEAR",
				URL: "https://jobs.ashbyhq.com/acme/3/application", ATS: "ashby",
			},
		},
		{
			name:   "ashby compensation tier salary when summary components are absent",
			source: "ashby_posting",
			raw: `{
				"publishedAt": "2026-11-03T00:00:00Z",
				"applyUrl": "https://jobs.ashbyhq.com/acme/4/application",
				"compensation": {
					"compensationTiers": [
						{"components": [
							{"compensationType": "Bonus", "minValue": null, "maxValue": null},
							{"compensationType": "Salary", "minValue": 90000, "maxValue": 110000, "currencyCode": "EUR", "interval": "1 YEAR"}
						]}
					]
				}
			}`,
			want: Hit{
				PostedAt: "2026-11-03T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown", SalaryPresent: true,
				Pay: "90000-110000 EUR / 1 YEAR",
				URL: "https://jobs.ashbyhq.com/acme/4/application", ATS: "ashby",
			},
		},
		{
			name:   "remotive board clock",
			source: "remotive",
			raw:    `{"url":"https://remotive.com/remote-jobs/software-dev/1","publication_date":"2026-11-01T00:00:00Z","job_type":"","salary":""}`,
			want: Hit{
				DateQuality: "board_publication", BoardPublishedAt: "2026-11-01T00:00:00Z",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://remotive.com/remote-jobs/software-dev/1", ListingURL: "https://remotive.com/remote-jobs/software-dev/1", ATS: "other",
			},
		},
		{
			name:   "himalayas last updated is not posted_at",
			source: "himalayas",
			raw: `{
				"pubDate": "2026-11-18T00:00:00Z",
				"expiryDate": "2026-12-18T00:00:00Z",
				"employmentType": "Full Time",
				"applicationLink": "https://himalayas.app/companies/acme/jobs/eng",
				"minSalary": 80000, "maxSalary": 120000, "salaryCurrency": "USD", "salaryPeriod": "month"
			}`,
			want: Hit{
				DateQuality: "last_updated", EmploymentType: "Full Time", Workplace: "unknown",
				SalaryPresent: true, Pay: "80000-120000 USD / month",
				ListingURL: "https://himalayas.app/companies/acme/jobs/eng",
				Deadline:   "2026-12-18T00:00:00Z", ATS: "other",
			},
			payHas: "month", payMiss: "960000",
		},
		{
			name:   "remoteok epoch is the board clock",
			source: "remoteok",
			raw: `{
				"id": "99", "epoch": 1700000000, "position": "Engineer",
				"url": "https://remoteok.com/remote-jobs/99",
				"apply_url": "https://boards.greenhouse.io/acme/jobs/99"
			}`,
			want: Hit{
				DateQuality: "board_publication", BoardPublishedAt: "2023-11-14T22:13:20Z",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://boards.greenhouse.io/acme/jobs/99", ListingURL: "https://remoteok.com/remote-jobs/99", ATS: "greenhouse",
			},
		},
		{
			name:   "remoteok legal object is not a job",
			source: "remoteok",
			raw:    `{"legal":"Please credit Remote OK.","last_updated":1700000000}`,
			want:   Hit{DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown"},
		},
		{
			name:   "workable published_on and on_site",
			source: "workable",
			raw:    `{"published_on":"2026-11-04","url":"https://apply.workable.com/acme/j/ABC","location":{"workplace":"on_site"}}`,
			want: Hit{
				PostedAt: "2026-11-04T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "on-site",
				URL: "https://apply.workable.com/acme/j/ABC", ATS: "workable",
			},
		},
		{
			name:   "smartrecruiters detail",
			source: "smartrecruiters_detail",
			raw: `{
				"releasedDate": "2026-11-05T00:00:00Z",
				"ref": "https://api.smartrecruiters.com/v1/companies/Acme/postings/1",
				"refNumber": "REF-9",
				"applyUrl": "https://jobs.smartrecruiters.com/Acme/1/apply",
				"postingUrl": "https://jobs.smartrecruiters.com/Acme/1",
				"typeOfEmployment": {"label": "Full-time"}
			}`,
			want: Hit{
				PostedAt: "2026-11-05T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "Full-time", Workplace: "unknown",
				URL: "https://jobs.smartrecruiters.com/Acme/1/apply", ListingURL: "https://jobs.smartrecruiters.com/Acme/1",
				ATS: "smartrecruiters", ReqID: "REF-9",
			},
		},
		{
			name:   "smartrecruiters ref is not the requisition id",
			source: "smartrecruiters_detail",
			raw: `{
				"releasedDate": "2026-11-05T00:00:00Z",
				"ref": "https://api.smartrecruiters.com/v1/companies/Acme/postings/2",
				"applyUrl": "https://jobs.smartrecruiters.com/Acme/2/apply"
			}`,
			want: Hit{
				PostedAt: "2026-11-05T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://jobs.smartrecruiters.com/Acme/2/apply", ATS: "smartrecruiters",
			},
		},
		{
			name:   "recruitee",
			source: "recruitee",
			raw: `{
				"published_at": "2026-11-06T00:00:00Z",
				"careers_apply_url": "https://acme.recruitee.com/o/eng",
				"employment_type_code": "fulltime",
				"salary": {"min": 4000, "max": 6000, "currency": "EUR", "period": "month"}
			}`,
			want: Hit{
				PostedAt: "2026-11-06T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "fulltime", Workplace: "unknown", SalaryPresent: true,
				Pay: "4000-6000 EUR / month", URL: "https://acme.recruitee.com/o/eng", ATS: "recruitee",
			},
		},
		{
			name:   "teamtailor telecommute",
			source: "teamtailor",
			raw:    `{"date_published":"2026-11-07T00:00:00Z","url":"https://careers.acme.com/jobs/1","_jobposting":{"jobLocationType":"TELECOMMUTE"}}`,
			want: Hit{
				PostedAt: "2026-11-07T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "remote",
				URL: "https://careers.acme.com/jobs/1", ATS: "teamtailor",
			},
		},
		{
			name:   "teamtailor rss remoteStatus",
			source: "teamtailor",
			raw:    `{"url":"https://careers.acme.com/jobs/2","remoteStatus":"hybrid"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "hybrid",
				URL: "https://careers.acme.com/jobs/2", ATS: "teamtailor",
			},
		},
		{
			name:   "pinpoint",
			source: "pinpoint",
			raw:    `{"published_at":"2026-11-08T00:00:00Z","url":"https://acme.pinpointhq.com/postings/1","employment_type":"full_time","workplace_type":"hybrid","deadline_at":"2026-12-08T00:00:00Z"}`,
			want: Hit{
				PostedAt: "2026-11-08T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "full_time", Workplace: "hybrid",
				URL: "https://acme.pinpointhq.com/postings/1", ATS: "pinpoint", Deadline: "2026-12-08T00:00:00Z",
			},
		},
		{
			name:   "gem first published",
			source: "gem",
			raw:    `{"first_published_at":"2026-11-09T00:00:00Z","absolute_url":"https://jobs.gem.com/acme/1"}`,
			want: Hit{
				PostedAt: "2026-11-09T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://jobs.gem.com/acme/1", ATS: "gem",
			},
		},
		{
			name:   "dover never invents a date",
			source: "dover",
			raw:    `{"created_at":"2026-11-10T00:00:00Z","updated_at":"2026-11-11T00:00:00Z","url":"https://app.dover.com/jobs/1"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://app.dover.com/jobs/1", ATS: "other",
			},
		},
		{
			name:   "breezy",
			source: "breezy",
			raw:    `{"published_date":"2026-11-11T00:00:00Z","url":"https://acme.breezy.hr/p/1","location":{"is_remote":true},"type":{"name":"Full-Time"}}`,
			want: Hit{
				PostedAt: "2026-11-11T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "Full-Time", Workplace: "remote",
				URL: "https://acme.breezy.hr/p/1", ATS: "breezy",
			},
		},
		{
			name:   "breezy is_remote false is not on-site",
			source: "breezy",
			raw:    `{"published_date":"2026-11-11T00:00:00Z","url":"https://acme.breezy.hr/p/2","location":{"is_remote":false}}`,
			want: Hit{
				PostedAt: "2026-11-11T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://acme.breezy.hr/p/2", ATS: "breezy",
			},
		},
		{
			name:   "personio",
			source: "personio",
			raw:    `{"id":"77","tenant":"acme","createdAt":"2026-11-12T00:00:00Z","office":"Berlin","employmentType":"permanent"}`,
			want: Hit{
				PostedAt: "2026-11-12T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "permanent", Workplace: "unknown",
				URL: "https://acme.jobs.personio.de/job/77", ATS: "personio",
			},
		},
		{
			name:   "personio host without a tenant",
			source: "personio",
			raw:    `{"id":"88","host":"jobs.acme.example","createdAt":"2026-11-12T00:00:00Z"}`,
			want: Hit{
				PostedAt: "2026-11-12T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://jobs.acme.example/job/88", ATS: "personio",
			},
		},
		{
			name:   "bamboohr detail ignores null isRemote",
			source: "bamboohr_detail",
			raw:    `{"datePosted":"2026-11-13T00:00:00Z","employmentStatusLabel":"Full-Time","locationType":"","isRemote":null,"url":"https://acme.bamboohr.com/careers/1"}`,
			want: Hit{
				PostedAt: "2026-11-13T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "Full-Time", Workplace: "unknown",
				URL: "https://acme.bamboohr.com/careers/1", ATS: "bamboohr",
			},
		},
		{
			name:   "rippling detail createdOn",
			source: "rippling_detail",
			raw:    `{"createdOn":"2026-11-14T00:00:00Z","url":"https://ats.rippling.com/acme/jobs/1"}`,
			want: Hit{
				PostedAt: "2026-11-14T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://ats.rippling.com/acme/jobs/1", ATS: "rippling",
			},
		},
		{
			name:   "rippling list has no date",
			source: "rippling_detail",
			raw:    `{"url":"https://ats.rippling.com/acme/jobs/2"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://ats.rippling.com/acme/jobs/2", ATS: "rippling",
			},
		},
		{
			name:   "eightfold epoch seconds",
			source: "eightfold",
			raw:    `{"t_create":1700000000,"canonicalPositionUrl":"https://acme.eightfold.ai/careers/job/1"}`,
			want: Hit{
				PostedAt: "2023-11-14T22:13:20Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://acme.eightfold.ai/careers/job/1", ATS: "eightfold",
			},
		},
		{
			name:   "workday relative text is not an ISO time",
			source: "workday_list",
			raw:    `{"postedOn":"Posted 30+ Days Ago","jobPostingInfo":{"jobReqId":"R-30","externalUrl":"https://acme.wd5.myworkdayjobs.com/en-US/job/R-30"}}`,
			want: Hit{
				DateQuality: "relative_text", EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://acme.wd5.myworkdayjobs.com/en-US/job/R-30", ATS: "workday", ReqID: "R-30",
			},
		},
		{
			name:   "workday posted today still has no ISO time",
			source: "workday_list",
			raw:    `{"postedOn":"Posted Today","jobPostingInfo":{"jobReqId":"R-1"}}`,
			want: Hit{
				DateQuality: "relative_text", EmploymentType: "unknown", Workplace: "unknown",
				ATS: "workday", ReqID: "R-1",
			},
		},
		{
			name:   "fourdayweek board clock",
			source: "fourdayweek",
			raw:    `{"published_at":"2026-11-15T00:00:00Z","url":"https://4dayweek.io/job/1","apply_url":"https://acme.example/jobs/1"}`,
			want: Hit{
				DateQuality: "board_publication", BoardPublishedAt: "2026-11-15T00:00:00Z",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://acme.example/jobs/1", ListingURL: "https://4dayweek.io/job/1", ATS: "other",
			},
		},
		{
			name:   "fourdayweek employer publish wins",
			source: "fourdayweek",
			raw:    `{"published_at":"2026-11-15T00:00:00Z","employer_published_at":"2026-11-10T00:00:00Z","url":"https://4dayweek.io/job/2"}`,
			want: Hit{
				PostedAt: "2026-11-10T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://4dayweek.io/job/2", ListingURL: "https://4dayweek.io/job/2", ATS: "other",
			},
		},
		{
			name:   "jobicy canonical url",
			source: "jobicy",
			raw:    `{"url":"https://jobicy.com/jobs/1-engineer","pubDate":"2026-11-16T00:00:00Z","jobType":"Full-Time","annualSalaryMin":100000,"annualSalaryMax":140000,"salaryCurrency":"USD"}`,
			want: Hit{
				DateQuality: "board_publication", BoardPublishedAt: "2026-11-16T00:00:00Z",
				EmploymentType: "Full-Time", Workplace: "unknown", SalaryPresent: true,
				Pay: "100000-140000 USD / year",
				URL: "https://jobicy.com/jobs/1-engineer", ListingURL: "https://jobicy.com/jobs/1-engineer", ATS: "other",
			},
		},
		{
			name:   "jobicy salary period is not forced to yearly",
			source: "jobicy",
			raw:    `{"url":"https://jobicy.com/jobs/2-designer","pubDate":"2026-11-16T00:00:00Z","salaryMin":40,"salaryMax":60,"salaryCurrency":"USD","salaryPeriod":"hourly","annualSalaryMin":80000,"annualSalaryMax":120000}`,
			want: Hit{
				DateQuality: "board_publication", BoardPublishedAt: "2026-11-16T00:00:00Z",
				EmploymentType: "unknown", Workplace: "unknown", SalaryPresent: true,
				Pay: "40-60 USD / hourly",
				URL: "https://jobicy.com/jobs/2-designer", ListingURL: "https://jobicy.com/jobs/2-designer", ATS: "other",
			},
		},
		{
			name:   "weworkremotely",
			source: "weworkremotely",
			raw:    `{"link":"https://weworkremotely.com/remote-jobs/acme-engineer","pubDate":"Mon, 02 Nov 2026 00:00:00 +0000","description":"<p>To apply: https://boards.greenhouse.io/acme/jobs/8</p>"}`,
			want: Hit{
				DateQuality: "board_publication", BoardPublishedAt: "2026-11-02T00:00:00Z",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://boards.greenhouse.io/acme/jobs/8", ListingURL: "https://weworkremotely.com/remote-jobs/acme-engineer", ATS: "greenhouse",
			},
		},
		{
			name:   "working nomads has no separate apply url",
			source: "workingnomads",
			raw:    `{"url":"https://www.workingnomads.com/jobs/1","pub_date":"2026-11-17T00:00:00Z","category":"development"}`,
			want: Hit{
				DateQuality: "board_publication", BoardPublishedAt: "2026-11-17T00:00:00Z",
				EmploymentType: "development", Workplace: "unknown",
				URL: "https://www.workingnomads.com/jobs/1", ListingURL: "https://www.workingnomads.com/jobs/1", ATS: "other",
			},
		},
		{
			name:   "indeed official iso date",
			source: "indeed",
			raw:    `{"postedDate":"2026-11-19T00:00:00Z","jobUrl":"https://www.indeed.com/viewjob?jk=1","applyUrl":"https://boards.greenhouse.io/acme/jobs/1","organicApplyStarts":40}`,
			want: Hit{
				PostedAt: "2026-11-19T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://boards.greenhouse.io/acme/jobs/1", ListingURL: "https://www.indeed.com/viewjob?jk=1", ATS: "greenhouse",
			},
		},
		{
			name:   "indeed without an iso date stays unknown",
			source: "indeed",
			raw:    `{"jobUrl":"https://www.indeed.com/viewjob?jk=2"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown",
				ListingURL: "https://www.indeed.com/viewjob?jk=2", ATS: "other",
			},
		},
		{
			name:   "linkedin relative text",
			source: "linkedin",
			raw:    `{"posted_text":"2 days ago","url":"https://www.linkedin.com/jobs/view/1","apply_url":"https://jobs.lever.co/acme/1"}`,
			want: Hit{
				DateQuality: "relative_text", EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://jobs.lever.co/acme/1", ListingURL: "https://www.linkedin.com/jobs/view/1", ATS: "lever",
			},
		},
		{
			name:   "hiring cafe does not keep applied_count or invent a date",
			source: "hiringcafe",
			raw:    `{"url":"https://hiringcafe.com/jobs/eng","apply_url":"https://boards.greenhouse.io/acme/jobs/3","applied_count":12,"datePosted":"2026-11-01T00:00:00Z"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://boards.greenhouse.io/acme/jobs/3", ListingURL: "https://hiringcafe.com/jobs/eng", ATS: "greenhouse",
			},
		},
		{
			name:   "weekday direct job link",
			source: "weekday",
			raw:    `{"url":"https://jobs.weekday.works/job/1","directJobLink":"https://jobs.ashbyhq.com/acme/1"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://jobs.ashbyhq.com/acme/1", ListingURL: "https://jobs.weekday.works/job/1", ATS: "ashby",
			},
		},
		{
			name:   "dice postedDate",
			source: "dice",
			raw:    `{"postedDate":"2026-11-21T00:00:00Z","detailsPageUrl":"https://www.dice.com/job-detail/abc","easyApply":true}`,
			want: Hit{
				PostedAt: "2026-11-21T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://www.dice.com/job-detail/abc", ListingURL: "https://www.dice.com/job-detail/abc", ATS: "other",
			},
		},
		{
			name:   "reed",
			source: "reed",
			raw:    `{"date":"2026-11-22T00:00:00Z","expirationDate":"2026-12-22T00:00:00Z","jobUrl":"https://www.reed.co.uk/jobs/eng/1","minimumSalary":40000,"maximumSalary":50000}`,
			want: Hit{
				PostedAt: "2026-11-22T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown", SalaryPresent: true,
				Pay: "40000-50000", URL: "https://www.reed.co.uk/jobs/eng/1",
				Deadline: "2026-12-22T00:00:00Z", ATS: "other",
			},
		},
		{
			name:   "reed keeps currency and salary type",
			source: "reed",
			raw:    `{"jobUrl":"https://www.reed.co.uk/jobs/eng/2","minimumSalary":15,"maximumSalary":20,"currency":"GBP","salaryType":"Hourly"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown", SalaryPresent: true,
				Pay: "15-20 GBP / Hourly", URL: "https://www.reed.co.uk/jobs/eng/2", ATS: "other",
			},
		},
		{
			name:   "reed yearly bounds only when those fields are present",
			source: "reed",
			raw:    `{"jobUrl":"https://www.reed.co.uk/jobs/eng/3","yearlyMinimumSalary":30000,"yearlyMaximumSalary":40000,"currency":"GBP"}`,
			want: Hit{
				DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown", SalaryPresent: true,
				Pay: "30000-40000 GBP / year", URL: "https://www.reed.co.uk/jobs/eng/3", ATS: "other",
			},
		},
		{
			name:   "usajobs",
			source: "usajobs",
			raw:    `{"MatchedObjectDescriptor":{"PublicationStartDate":"2026-11-23","ApplicationCloseDate":"2026-12-23","PositionURI":"https://www.usajobs.gov/job/1","PositionID":"US-1"}}`,
			want: Hit{
				PostedAt: "2026-11-23T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL: "https://www.usajobs.gov/job/1", ListingURL: "https://www.usajobs.gov/job/1",
				ReqID: "US-1", Deadline: "2026-12-23T00:00:00Z", ATS: "other",
			},
		},
		{
			name:   "usajobs apply uri array keeps the query",
			source: "usajobs",
			raw: `{
				"MatchedObjectDescriptor": {
					"PublicationStartDate": "2026-11-24",
					"ApplyURI": ["", "https://www.usajobs.gov/job/2/apply?agency=ABC&who=me"],
					"PositionURI": "https://www.usajobs.gov/job/2",
					"PositionID": "US-2"
				}
			}`,
			want: Hit{
				PostedAt: "2026-11-24T00:00:00Z", DateQuality: "employer_publish",
				EmploymentType: "unknown", Workplace: "unknown",
				URL:        "https://www.usajobs.gov/job/2/apply?agency=ABC&who=me",
				ListingURL: "https://www.usajobs.gov/job/2",
				ReqID:      "US-2", ATS: "other",
			},
		},
		{
			name:   "unknown source",
			source: "glassdoor",
			raw:    `{"date":"2026-11-01T00:00:00Z","url":"https://glassdoor.com/job/1","salary":"est. 100000"}`,
			want:   Hit{DateQuality: "unknown", EmploymentType: "unknown", Workplace: "unknown"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Normalize(tc.source, []byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %#v\nwant %#v", got, tc.want)
			}
			if tc.payHas != "" && !strings.Contains(got.Pay, tc.payHas) {
				t.Fatalf("pay %q missing %q", got.Pay, tc.payHas)
			}
			if tc.payMiss != "" && strings.Contains(got.Pay, tc.payMiss) {
				t.Fatalf("pay %q contains %q", got.Pay, tc.payMiss)
			}
		})
	}
}

func TestNormalizeRejectsBadJSON(t *testing.T) {
	if _, err := Normalize("lever_posting", []byte(`[`)); err == nil {
		t.Fatal("expected error")
	}
	if _, err := Normalize("lever_posting", []byte(`[]`)); err == nil {
		t.Fatal("expected object")
	}
	got, err := Normalize("nope", []byte(`{"postedOn":"Posted Today"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.PostedAt != "" || got.DateQuality != "unknown" {
		t.Fatalf("%#v", got)
	}
}

func TestATSHostMatchesDomainNotSubstring(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"https://jobs.lever.co/acme", "lever"},
		{"https://lever.co/acme", "lever"},
		{"https://lever.co.example.org/jobs/1", ""},
		{"https://notlever.co/jobs/1", ""},
		{"https://boards.greenhouse.io/acme", "greenhouse"},
		{"https://greenhouse.io.example.org/x", ""},
		{"https://jobs.ashbyhq.com/acme", "ashby"},
		{"https://ashbyhq.com.example.org/x", ""},
		{"https://acme.wd5.myworkdayjobs.com/job", "workday"},
		{"https://acme.myworkday.com/job", "workday"},
		{"https://myworkdayjobs.com.example.org/x", ""},
		{"https://apply.workable.com/acme", "workable"},
		{"https://jobs.smartrecruiters.com/Acme/1", "smartrecruiters"},
		{"https://smartrecruiters.com.example.org/x", ""},
		{"https://acme.recruitee.com/o/eng", "recruitee"},
		{"https://acme.teamtailor.com/jobs", "teamtailor"},
		{"https://acme.teamtailor.se/jobs", "teamtailor"},
		{"https://acme.teamtailor.co.uk/jobs", "teamtailor"},
		{"https://teamtailor.example.org/jobs", ""},
		{"https://notteamtailor.com/jobs", ""},
		{"https://acme.pinpointhq.com/postings", "pinpoint"},
		{"https://jobs.gem.com/acme", "gem"},
		{"https://gem.com.example.org/x", ""},
		{"https://acme.breezy.hr/p/1", "breezy"},
		{"https://acme.jobs.personio.de/job/1", "personio"},
		{"https://acme.jobs.personio.com/job/1", "personio"},
		{"https://personio.de.example.org/x", ""},
		{"https://acme.bamboohr.com/careers/1", "bamboohr"},
		{"https://ats.rippling.com/acme/jobs/1", "rippling"},
		{"https://acme.eightfold.ai/careers/job/1", "eightfold"},
		{"https://eightfold.ai.example.org/x", ""},
	}
	for _, tc := range cases {
		if got := atsFromURL(tc.raw); got != tc.want {
			t.Errorf("%s got %q want %q", tc.raw, got, tc.want)
		}
	}
}
