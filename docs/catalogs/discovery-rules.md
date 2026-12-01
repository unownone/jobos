# Discovery rules

This sheet is the contract for find and apply. A starter that disagrees with it is wrong. Fetch the public JSON or call the official MCP, pass **one job object** to `normalize_hit` with the starter's `source` string, then `create_job` with the returned `create_job` object plus company and title. Do not re-decide the date math. Go already did it.

Discovery never Easy Applies. Find cap is 12. Apply cap is 5. There is no 24-hour or 48-hour cutoff.

## Write the decision on create

Find writes `posted_at`, `research`, and `apply_packet` in `create_job`, not in a later patch. `update_job` can still fill `research` and `apply_packet` after deep-research.

`posted_at` is ISO-8601 only when `research.date_quality` is `employer_publish`. Copy it from `normalize_hit`. Do not copy `updated_at`, a board clock, or a relative phrase into `posted_at`.

Before `f-research`: if `date_quality` is `employer_publish` and `posted_at` is older than 30 days, set `skipped` with that reason unless the company is already on the candidate's named list. An old dated row does not spend a research call. Any other date quality stays eligible and ranks behind a true publish time. Inside the window, newest `posted_at` first.

Record the last completed source in the loop note so the next tick does not restart at the top of this list.

## Field contract

No new columns. `research` is already a JSON object on the job.

- `research.date_quality` is `employer_publish`, `board_publication`, `last_updated`, `relative_text`, or `unknown`.
- `research.board_published_at` holds a real board clock that is not the employer's publish time.
- `research.employment_type` is the feed's own string, or `unknown`.
- `research.workplace` is `on-site`, `remote`, `hybrid`, `unspecified`, or `unknown`. Lever's official value is `on-site`, with the hyphen. Ashby uses `workplaceType` (`OnSite`, `Hybrid`, `Remote`). `isRemote` is not the workplace.
- `research.salary_present` is true only for an employer-stated range. Glassdoor "est." stays false. Himalayas min and max follow `salaryPeriod` and are not annualized. The employer's string goes in `pay`.
- `research.applicant_count_text` and `research.applicant_count_source` are set only when the human's own browser shows the phrase. A missing count is left out. Never store `0`. Hiring Cafe `applied_count` counts Hiring Cafe users, not the employer's applicants. Indeed `organicApplyStarts` is apply-starts on the page, not a public API field, so it is not stored from a scraper.
- `research.repost` is true only for a LinkedIn "Reposted" label, a new Greenhouse or Lever posting id, or a new `first_published`. `updated_at` is an edit.
- `apply_packet.ats` is the host: `greenhouse`, `lever`, `ashby`, `workday`, `workable`, `smartrecruiters`, `recruitee`, `teamtailor`, `pinpoint`, `gem`, `breezy`, `personio`, `bamboohr`, `rippling`, `eightfold`, or `other`.
- `apply_packet.url` is the employer or hosted apply URL. `apply_packet.listing_url` is the board page when attribution requires it. Keep both for Remotive, Himalayas, RemoteOK, We Work Remotely, and Jobicy.
- `apply_packet.deadline` takes Greenhouse `application_deadline` or Himalayas `expiryDate`. `validThrough` on schema.org is expiry, not `posted_at`. schema.org `datePosted` may become `posted_at` only when it was read from the employer page's own JobPosting block.

Visa and work authorization stay prose in the description, or a copied Greenhouse question. Do not invent a boolean. The only structured exceptions to copy as text are Greenhouse `metadata` or questions, and schema.org `eligibilityToWorkRequirement` when the page has it.

## Dedup and claim

Dedup order is apply URL, then company + title + location. Feed rows match on the employer URL when they have one, and also store the board URL.

`list_jobs` with `sort=posted_at` and `dir=desc` is the apply order. Empty `posted_at` sorts after real timestamps. The card includes `posted_at`, `ats`, `pay`, `score`, and `apply_kind`.

Apply claims `apply_ready` first by `posted_at` desc, then human-approved `shortlisted` the same way, still inside the cap of 5. Newest `employer_publish` first in each group. Undated rows come after those. Apply opens `apply_packet.url`. It does not POST Greenhouse's application endpoint or Lever's keyed apply endpoint. Lever's keyed POST returns 429 above two requests a second. That client is not built.

Greenhouse questions are copied during find from detail `?questions=true`. Ashby questions are read from the public careers GraphQL `ApiJobPosting` (`applicationForm`) without submitting. Lever's questions are on the hosted form, and apply stops if a required answer is not in the profile.

One memory fact per new portal quirk (EU host, 429, 24-hour delay, Recruitee token). No JD text in memory.

Exa and Parallel stay research tools. They are not a job index. Prefer `ats-jobs` plus `normalize_hit`. Do not send Adzuna through job-scout unless the human has accepted those terms.

## Tier A, every cycle, no key

Named-company JSON comes before any aggregator. Use local `ats-jobs-mcp` (`find_company_board`, `list_open_jobs`) or the public URL. Hosted companyfacts.dev stays off the default (10 free calls, then paid).

### Greenhouse — `source` `greenhouse_detail`

List `GET https://boards-api.greenhouse.io/v1/boards/{token}/jobs` is for discovery. `posted_at` comes from detail `GET https://boards-api.greenhouse.io/v1/boards/{token}/jobs/{id}` field `first_published`. Questions and pay come from that detail with `?questions=true&pay_transparency=true`. EU host is `boards-api.eu.greenhouse.io` when the careers host is `job-boards.eu.greenhouse.io` or `boards.eu.greenhouse.io`. If the region is unknown, try the US host, then the EU host. Never copy `updated_at` into `posted_at`. `application_deadline` is `apply_packet.deadline`.

### Lever — `source` `lever_posting`

`GET https://api.lever.co/v0/postings/{site}?mode=json`, or `https://api.eu.lever.co/v0/postings/{site}?mode=json` when the board is `jobs.eu.lever.co`. `workplaceType` is `unspecified`, `on-site`, `remote`, `hybrid`. `salaryRange` is optional. `applyUrl` is the packet URL. `createdAt` is undocumented: a 13-digit value is milliseconds and may become `posted_at`; any other integer stays raw with `date_quality: unknown`. No applicant count. No custom questions on this API.

### Ashby — `source` `ashby_posting`

`GET https://api.ashbyhq.com/posting-api/job-board/{slug}?includeCompensation=true`. `publishedAt` is `posted_at`. `applyUrl` is the packet URL. `jobUrl` is `listing_url`. Pay is stored only when the employer opted in (`compensationTierSummary` or a salary component with min and max, and the display flag is not false). A 401 on POST is the authenticated API. The public read is GET. Read questions from the public careers GraphQL `ApiJobPosting` `applicationForm` without submitting.

### Work at a Startup

Cookieless `workatastartup-mcp` (`search_jobs`, `get_company_details`, `get_job_details`, `filter_jobs_by_skills`). Stop using it if the server starts requiring `WAAS_COOKIE`. The login client `waasuapi` stays rejected. There is no `normalize_hit` source for this MCP; copy a real publish time only when the payload has one, otherwise `date_quality: unknown`.

### Remotive — `source` `remotive`

`GET https://remotive.com/api/remote-jobs`. `publication_date` is `board_published_at` with `date_quality: board_publication`. The feed is 24 hours late. About four calls a day, and more than two a minute gets blocked. `job_type` is employment type and is often empty. `candidate_required_location` is the real location filter. Credit Remotive, link the Remotive `url`, and do not resubmit the rows to other boards.

### Himalayas — `source` `himalayas`

`GET https://himalayas.app/jobs/api/search` or MCP `https://mcp.himalayas.app/mcp` tool `search_jobs`. No key required. Optional free key raises the limit. JSON `pubDate` is last updated, so `date_quality` is `last_updated` and `posted_at` stays empty. `employmentType`, `seniority`, and `country` (ISO alpha-2, including `IN`) are native. Apply uses `applicationLink` as `listing_url`. An employer URL goes in `url` only after it was opened from that page, and the notes still name Himalayas. `expiryDate` is `apply_packet.deadline`. Min and max follow `salaryPeriod` and are not annualized.

### RemoteOK — `source` `remoteok`

`GET https://remoteok.com/api`. Skip the leading legal object. Pass one job object, not the array. `epoch` or `date` is the board clock until a live legal header says otherwise. Keep the RemoteOK `url` and `apply_url`. Credit RemoteOK. The public feed is about 24 hours behind.

## Tier B, public company boards and feeds, no key

Run these when the company host is already known, or when the named company is not on Greenhouse, Lever, or Ashby. Each starter names the URL, the date field, and the `source` string. They are skills, not a new crawler.

- Workable, `source` `workable`: `POST https://apply.workable.com/api/v3/accounts/{slug}/jobs`. Date is `published` or `published_on`. Workplace is `location.workplace` (`remote`, `hybrid`, `on_site`). Back off on HTTP 429. Documented pace is about 10 requests per 10 seconds.
- SmartRecruiters public Posting API, `source` `smartrecruiters_detail`: `GET https://api.smartrecruiters.com/v1/companies/{slug}/postings`. `releasedDate` is `posted_at`. List rows have `ref`, not the apply link. `ref` is the detail API URL. `refNumber` is `req_id`, and `req_id` stays empty when `refNumber` is absent. Detail has `applyUrl` and `postingUrl`. The public page is `https://jobs.smartrecruiters.com/{slug}/{id}`. The partner Job Board API stays rejected.
- Recruitee, `source` `recruitee`: `GET https://{company}.recruitee.com/api/offers/`. `published_at` is the publish time. `careers_apply_url` is the packet URL. `employment_type_code` and `salary` are the tags. A careers-site token may be required after 10 February 2027. Stop on 401 and write that as a memory fact.
- Teamtailor career host, `source` `teamtailor`: `GET https://{host}/jobs.json`. `date_published` is the publish time. Remote is `_jobposting.jobLocationType == TELECOMMUTE`, otherwise `unknown`. RSS `remoteStatus` is `none`, `hybrid`, or `fully` when the JSON feed is missing it. The item `url` is the apply page. `api.teamtailor.com` is keyed and is not this feed.
- Pinpoint, `source` `pinpoint`: `GET https://{slug}.pinpointhq.com/postings.json`. `published_at` may become `posted_at`. Pass one posting object.
- Gem ATS only, boards on `jobs.gem.com`, `source` `gem`: `GET https://api.gem.com/job_board/v0/{slug}/job_posts/`. `first_published_at` is `posted_at`. Gem's sourcing CRM is not a seeker API.
- Dover, `source` `dover`: public `GET .../api/v1/careers-page/{uuid}/jobs` is metadata only and has no posted date on the list. `date_quality: unknown`. Rank it behind dated rows. Do not invent a publish time.
- Breezy, `source` `breezy`: `GET https://{slug}.breezy.hr/json`. `published_date` is `posted_at`. `location.is_remote` true is `remote`. False is not `on-site`. `type.name` is employment type.
- Personio, `source` `personio`: `GET https://{tenant}.jobs.personio.de/xml?language=en` (some tenants use `.personio.com`). Convert one offer to JSON before `normalize_hit`. `createdAt` is the publish time. Pass `id` plus `host` with no tenant, or `id` plus `tenant` with no host. Tenant-only builds `https://{tenant}.jobs.personio.de/job/{id}`. A host is used as given. `office` is location text. `api.personio.de` is keyed and is not this feed.
- BambooHR, `source` `bamboohr_detail`: list `GET https://{company}.bamboohr.com/careers/list` for `employmentStatusLabel` and `locationType`. Detail `GET .../careers/{id}/detail` for `datePosted`. List `isRemote` is often null. Null is not a workplace.
- Rippling, `source` `rippling_detail`: list `GET https://api.rippling.com/platform/api/ats/v1/board/{slug}/jobs` has no date. Detail `createdOn` is `posted_at`. List `url` is the apply page.
- Eightfold, `source` `eightfold`: `GET {host}/api/apply/v2/jobs` (or `/api/pcsx/search` on migrated sites), 10 per page. `t_create` is epoch seconds and may become `posted_at`. `canonicalPositionUrl` or `positionUrl` is the apply URL. On a WAF block, record `blocked` and do not invent rows.
- Workday, known host only, `source` `workday_list`: `POST https://{tenant}.{wdN}.myworkdayjobs.com/wday/cxs/{tenant}/{site}/jobs`. `postedOn` is relative text (`Posted Today`, `Posted 30+ Days Ago`). `date_quality` is `relative_text`. Do not invent an ISO time from "30+ days". Detail `jobPostingInfo.jobReqId` is `apply_packet.req_id`.
- 4dayweek.io, `source` `fourdayweek`: `GET /api/v2/jobs` and MCP `https://4dayweek.io/api/mcp`. Credit and link back. Do not republish as another board. The public feed can lag about 48 hours, so the date is `board_publication` unless the payload has a separate employer publish time (`employer_published_at` or `first_published`).
- Jobicy, `source` `jobicy`: `GET https://jobicy.com/api/jobs`. Last 7 days. Poll at most once an hour. Attribute Jobicy and keep the canonical URL. No wallet key for the public feed. `pubDate` is `board_publication`.
- We Work Remotely, `source` `weworkremotely`: `https://weworkremotely.com/remote-jobs.rss` and category RSS. `pubDate` is `board_publication`. The link is the WWR page. The employer apply link is inside the description under "To apply".
- Working Nomads, `source` `workingnomads`: `GET https://www.workingnomads.com/api/exposed_jobs/`. `pub_date` is `board_publication`. The snapshot is small. There is no separate apply URL.

## Tier C, official, only after the human has connected it

These starters begin with "if the key or OAuth session is missing, skip this source and say so." They are not the default for every tenant.

- Indeed MCP `https://mcp.indeed.com/claude/mcp`, tools `search_jobs` and `get_job_details`. No applicant-count tool. If OAuth is missing, use the human's browser on public Indeed search. Do not scrape. JobSpy's `date_posted` is the day the job was added to Indeed, so it is not an employer publish time even if someone later opts into a fork.
- Dice MCP `https://mcp.dice.com/mcp`, tool `search_jobs`. `postedDate` may become `posted_at` when it is an ISO time. `detailsPageUrl` is the packet URL. `easyApply` means the apply page is on Dice. Find still does not submit it.
- Reed Jobseeker API, free key, HTTP Basic with the key as the username. `GET /api/1.0/search` and `GET /api/1.0/jobs/{id}`.
- USAJobs, free key from developer.usajobs.gov. `GET https://data.usajobs.gov/api/search`. `Authorization-Key` is the API key. `User-Agent` is the signup email. `PublicationStartDate` is `posted_at`. `ApplicationCloseDate` is `deadline`. `ApplyURI` is an array; the first nonempty URL is the packet URL, before `PositionURI`.
- Levels.fyi consumer MCP `https://mcp.levels.fyi/` is an optional pay lookup, not a job feed. Do not scrape the encrypted job-search XHR.

## Tier D, browser, already in the loop

- LinkedIn Jobs, list only, human's browser. Copy the visible date, a "Reposted" label, and the applicant phrase. Do not install a new MCP. `stickerdaniel/linkedin-mcp-server` stays fork, and only if the human owns the session. `submit_easy_apply`, `send_message`, and `reply_to_conversation` stay off on find. The 3 November 2025 User Agreement forbids scrapers, bots, and browser plugins that copy the service.
- Google dorks only for a board that was not already fetched as JSON. Open the employer page before shortlisting. Google cards go stale.
- Hiring Cafe in the browser. On HTTP 403, write `blocked` and do not invent listings. Do not add an Apify actor. Do not store `applied_count` as the employer's applicant count.
- Wellfound in the browser. There is no public jobs API. Recruiter MCPs at `wellfound.com/api/mcp` are not discovery.
- Weekday is Next.js on `jobs.weekday.works`, not a Workable board. Follow `directJobLink` to the employer and then use that employer's tier A or B rule.
- Networks stay `apply_kind: network`: Flexiple, Turing, Toptal, Lemon.io, BairesDev.

## Never in the default loop

JobSpy and `mcp-jobspy`, proxy pools, Naukri `jobapi`, Instahyre, Cutshort, Shine, Hirist, Foundit, TimesJobs, Bayt, GulfTalent, Naukrigulf, SEEK, JobStreet, ZipRecruiter, Glassdoor, Built In, SimplyHired, iCIMS, Taleo, and SuccessFactors as if they were stable JSON. Also Apify indexes, TheirStack, Coresignal, Fantastic.jobs, Mantiks, Jooble as a platform default, Adzuna as a shared key, Remote Rocketship's membership API, The Muse Jobs API (retired about 9 November 2026), Greenhouse Harvest, Lever's keyed apply POST, SmartRecruiters' partner API, Easy Apply or account creation on the find lane, and republishing Remotive, Himalayas, RemoteOK, or 4dayweek into another board.

EU-Startups has no dated feed. Arbeitnow's API is real (`created_at` in Unix seconds, `remote`, `visa_sponsorship`) and stays off until a human accepts the personal, non-commercial terms. Welcome to the Jungle has no public marketplace jobs API.

Enhancv's 25-recruiter note and Jobloo's Monday-versus-Sunday numbers stay notes. They do not change the cap. There is no ghost-job auto-reject.
