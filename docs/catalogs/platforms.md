# Platform catalog

Discovery coverage map. The order and the date rules are [`discovery-rules.md`](discovery-rules.md). Mark a row `active` in your fork when a bot actually runs it. Default here is the intended template set.

Legend for `kind`:

- `board` — public or authenticated job listings
- `career` — company career site
- `network` — talent marketplace; often apply-to-join, not a JD
- `feed` — public API / RSS
- `dork` — search operators over public ATS pages

`normalize_hit` source is the string passed with one job object. Starters live in `skills/starters/`.

## Tier A, every cycle, no key

Named-company JSON before any aggregator. Then the remote feeds.

| id | name | kind | start url | auth | normalize_hit | discovery method | apply notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| greenhouse | Greenhouse | career | `GET https://boards-api.greenhouse.io/v1/boards/{token}/jobs` | none | `greenhouse_detail` | Detail `GET .../jobs/{id}?questions=true&pay_transparency=true`. EU host when the careers host is EU. `first_published` only. | Hosted URL. Do not POST the application endpoint |
| lever | Lever | career | `GET https://api.lever.co/v0/postings/{site}?mode=json` | none | `lever_posting` | EU API when the board is `jobs.eu.lever.co`. 13-digit `createdAt` only. | Hosted form. Questions are not on this API |
| ashby | Ashby | career | `GET https://api.ashbyhq.com/posting-api/job-board/{slug}?includeCompensation=true` | none | `ashby_posting` | Public read is GET. Questions from `ApiJobPosting.applicationForm` without submitting. | Hosted URL |
| workatastartup | Work at a Startup | board | https://www.workatastartup.com | none | none | Cookieless `workatastartup-mcp`. Stop if it requires `WAAS_COOKIE`. | YC companies; apply URL in packet |
| remotive | Remotive | feed | `GET https://remotive.com/api/remote-jobs` | none | `remotive` | `publication_date` is a board clock, 24 hours late. About four calls a day. | Credit Remotive. Keep the Remotive URL |
| himalayas | Himalayas | feed | `GET https://himalayas.app/jobs/api/search` | none | `himalayas` | MCP `https://mcp.himalayas.app/mcp` tool `search_jobs`. `pubDate` is last updated. | `applicationLink` is the listing. Do not annualize pay |
| remoteok | RemoteOK | feed | `GET https://remoteok.com/api` | none | `remoteok` | Skip the legal object. `epoch` or `date` is the board clock. | Credit RemoteOK. Keep `url` and `apply_url` |

## Tier B, public company boards and feeds, no key

When the company host is already known, or the named company is not on Greenhouse, Lever, or Ashby.

| id | name | kind | start url | auth | normalize_hit | discovery method | apply notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| workable | Workable | career | `POST https://apply.workable.com/api/v3/accounts/{slug}/jobs` | none | `workable` | `published` or `published_on`. `location.workplace`. Back off on 429. | Hosted Workable URL |
| smartrecruiters | SmartRecruiters | career | `GET https://api.smartrecruiters.com/v1/companies/{slug}/postings` | none | `smartrecruiters_detail` | `releasedDate` is `posted_at`. Detail has `applyUrl`. Partner API stays rejected. | `https://jobs.smartrecruiters.com/{slug}/{id}` |
| recruitee | Recruitee | career | `GET https://{company}.recruitee.com/api/offers/` | none | `recruitee` | `published_at`, `careers_apply_url`. Stop on 401 after the token date and write a memory fact. | Hosted careers URL |
| teamtailor | Teamtailor | career | `GET https://{host}/jobs.json` | none | `teamtailor` | `date_published`. `TELECOMMUTE` or RSS `remoteStatus`. Keyed `api.teamtailor.com` is not this feed. | Item `url` is the apply page |
| pinpoint | Pinpoint | career | `GET https://{slug}.pinpointhq.com/postings.json` | none | `pinpoint` | `published_at` may become `posted_at`. Pass one posting. | Posting `url` |
| gem | Gem | career | `GET https://api.gem.com/job_board/v0/{slug}/job_posts/` | none | `gem` | Boards on `jobs.gem.com` only. `first_published_at`. | Gem sourcing CRM is not a seeker API |
| dover | Dover | career | `GET .../api/v1/careers-page/{uuid}/jobs` | none | `dover` | Metadata only. `date_quality: unknown`. Rank behind dated rows. | Do not invent a publish time |
| breezy | Breezy | career | `GET https://{slug}.breezy.hr/json` | none | `breezy` | `published_date`. `location.is_remote` true is remote. `type.name` is employment type. | Breezy URL |
| personio | Personio | career | `GET https://{tenant}.jobs.personio.de/xml?language=en` | none | `personio` | `createdAt`. Some tenants use `.personio.com`. `office` is location text. | `https://{tenant}.jobs.personio.de/job/{id}` |
| bamboohr | BambooHR | career | `GET https://{company}.bamboohr.com/careers/list` | none | `bamboohr_detail` | Detail `.../careers/{id}/detail` field `datePosted`. List `isRemote` is often null. | Detail URL |
| rippling | Rippling | career | `GET https://api.rippling.com/platform/api/ats/v1/board/{slug}/jobs` | none | `rippling_detail` | List has no date. Detail `createdOn` is `posted_at`. | List `url` is the apply page |
| eightfold | Eightfold | career | `GET {host}/api/apply/v2/jobs` | none | `eightfold` | `t_create` is epoch seconds. On a WAF block, record `blocked`. | `canonicalPositionUrl` or `positionUrl` |
| workday | Workday | career | `POST https://{tenant}.{wdN}.myworkdayjobs.com/wday/cxs/{tenant}/{site}/jobs` | none | `workday_list` | Known host only. `postedOn` is `relative_text`. Do not invent an ISO time. | `jobPostingInfo.jobReqId` |
| fourdayweek | 4dayweek | feed | `GET https://4dayweek.io/api/v2/jobs` | none | `fourdayweek` | MCP `https://4dayweek.io/api/mcp`. Board clock unless the payload has an employer publish time. Can lag about 48 hours. | Credit and link back. Do not republish |
| jobicy | Jobicy | feed | `GET https://jobicy.com/api/jobs` | none | `jobicy` | Last 7 days. Poll at most once an hour. `pubDate` is a board clock. | Keep the canonical URL |
| weworkremotely | We Work Remotely | feed | `https://weworkremotely.com/remote-jobs.rss` | none | `weworkremotely` | `pubDate` is a board clock. Category RSS too. | Employer link is under "To apply" in the description |
| workingnomads | Working Nomads | feed | `GET https://www.workingnomads.com/api/exposed_jobs/` | none | `workingnomads` | `pub_date` is a board clock. Small snapshot. | No separate apply URL |

## Tier C, official, only after the human has connected it

If the key or OAuth session is missing, skip the source and say so.

| id | name | kind | start url | auth | normalize_hit | discovery method | apply notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| indeed | Indeed | board | `https://mcp.indeed.com/claude/mcp` | OAuth | `indeed` | Tools `search_jobs` and `get_job_details`. No applicant-count tool. Without OAuth, the human's browser on public search. | Do not scrape. JobSpy `date_posted` is not an employer publish time |
| dice | Dice | board | `https://mcp.dice.com/mcp` | OAuth | `dice` | Tool `search_jobs`. ISO `postedDate` may become `posted_at`. | `detailsPageUrl`. `easyApply` stays unsubmitted on find |
| reed | Reed | board | `GET /api/1.0/search` | free key | `reed` | HTTP Basic, key as the username. Detail `GET /api/1.0/jobs/{id}`. | Skip when the key is missing |
| usajobs | USAJobs | board | `GET https://data.usajobs.gov/api/search` | free key | `usajobs` | `Authorization-Key` is the API key. `User-Agent` is the signup email. | `PublicationStartDate` is `posted_at`. `ApplicationCloseDate` is the deadline |
| levelsfyi | Levels.fyi | board | `https://mcp.levels.fyi/` | optional | none | Optional pay lookup, not a job feed. | Do not scrape the encrypted job-search XHR |

## Tier D, browser

| id | name | kind | start url | auth | normalize_hit | discovery method | apply notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| linkedin | LinkedIn Jobs | board | https://www.linkedin.com/jobs | session | `linkedin` | List only in the human's browser. Copy the visible date, a Reposted label, and the applicant phrase. | Easy Apply is apply-role only. Do not click it on find |
| google_jobs | Google Jobs | board | Google Jobs UI | none | none | Search plus the Jobs pack. Open the employer page. | Store the employer apply URL, not only the Google card |
| google_dorks | Google ATS dorks | dork | web search | none | none | Only for a board that was not already fetched as JSON. | Google cards go stale |
| hiringcafe | Hiring Cafe | board | https://hiringcafe.com | none | `hiringcafe` | Browser. On HTTP 403, write `blocked`. `applied_count` is not the employer's applicant count. | Employer `apply_url`, then that employer's tier A or B rule |
| wellfound | Wellfound | board | https://wellfound.com | session optional | none | Browser. No public jobs API. | Recruiter MCPs at `wellfound.com/api/mcp` are not discovery |
| weekday | Weekday | board | https://jobs.weekday.works | none | `weekday` | Next.js, not Workable. Follow `directJobLink`, then the employer's tier A or B rule. | Do not invent a Weekday MCP |
| flexiple | Flexiple | network | https://flexiple.com | profile | none | Open roles if listed; else network apply | `apply_kind: network` |
| turing | Turing | network | https://www.turing.com | profile | none | Vetting flow, not a classic board | Packet = how to pass intake |
| bairesdev | BairesDev | network | https://www.bairesdev.com | profile | none | Careers plus recruiter path | Often outreach plus a careers page |
| toptal | Toptal | network | https://www.toptal.com | profile | none | Apply to network | Screening process is the apply |
| lemonio | Lemon.io | network | https://lemon.io | profile | none | Apply to network | Matching, not a JD board |
| amazon | Amazon Jobs | career | https://www.amazon.jobs | account | none | See big-tech catalog. Often Workday once the host is known. | Packet must include req id |
| microsoft | Microsoft Careers | career | https://jobs.careers.microsoft.com | account | none | big-tech catalog | |
| google | Google Careers | career | https://www.google.com/about/careers | account | none | big-tech catalog | |
| uber | Uber Careers | career | https://www.uber.com/careers | account | none | big-tech catalog | |

Add rows in your fork. Do not delete template rows; mark `ignored` in a local note instead.

MCP / skill coverage for these rows lives in [`skills-and-mcps.md`](skills-and-mcps.md) and [`skills/lists/INDEX.md`](../../skills/lists/INDEX.md). Do not invent an MCP because a platform is listed here.

## Google dork patterns

Use these only for a board that was not already fetched as JSON. Swap the title fragment for the candidate's targets.

```
site:boards.greenhouse.io "{title}"
site:jobs.lever.co "{title}"
site:jobs.ashbyhq.com "{title}"
site:*.myworkdayjobs.com "{title}"
site:apply.workable.com "{title}"
site:jobs.smartrecruiters.com "{title}"
site:amazon.jobs "{title}"
site:jobs.careers.microsoft.com "{title}"
site:careers.google.com "{title}"
site:uber.com/careers "{title}"
"{title}" ("we're hiring" OR "job id" OR "requisition") after:2026-01-01
```

Always open the employer page before shortlisting. Google cards go stale.

## LinkedIn Jobs

Discovery may copy the visible date, a "Reposted" label, the applicant phrase, job id, title, company, location, apply type, and listing URL.

Discovery may not click Easy Apply, submit the modal, or message the poster. If a listing is Easy Apply, set `apply_kind: linkedin_easy_apply` and leave it for apply.

## Networks without a board

Toptal, Lemon.io, Turing, Flexiple, BairesDev:

```yaml
apply_kind: network
apply_packet:
  url: "https://..."
  steps:
    - "Create profile with candidate.yaml identity"
    - "Upload resume-primary.pdf"
    - "Complete screening as documented"
```

Do not pretend there is a JD. Score the network against the candidate's goals.

## Dedup keys

1. Normalized apply URL (strip tracking query params)
2. Else `(company_normalized, title_normalized, location_normalized)`
3. Feed rows also match on the employer URL when they have one, and store the board URL

When merging, keep the richest JD and union the source list (`sources: [linkedin, indeed]`).
