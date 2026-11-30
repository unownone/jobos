# Apply packet

Discovery fills this. Apply follows it. If a field is unknown, write `unknown` — do not omit.

`research` is stored on the job as `research`. `apply_packet` is stored on the job as `apply_packet`. They are separate fields, matching the MCP `create_job` payload. Do not nest `research` under `apply_packet`.

The field contract is [`docs/catalogs/discovery-rules.md`](../docs/catalogs/discovery-rules.md). `normalize_hit` fills the date and the packet URL. `posted_at` on the job is ISO-8601 only when `research.date_quality` is `employer_publish`.

```yaml
research:
  date_quality: unknown          # employer_publish | board_publication | last_updated | relative_text | unknown
  board_published_at: ""         # board clock that is not the employer publish time
  employment_type: unknown       # the feed's own string
  workplace: unknown             # on-site | remote | hybrid | unspecified | unknown
  salary_present: false          # true only for an employer-stated range
  # applicant_count_text and applicant_count_source only when the human's browser shows the phrase
  # repost: true only for a LinkedIn "Reposted" label, a new Greenhouse or Lever id, or a new first_published
apply_packet:
  url: ""                  # employer or hosted apply URL. Apply opens this.
  listing_url: ""          # board page when attribution requires it
  ats: ""                  # greenhouse | lever | ashby | workday | workable | smartrecruiters | recruitee | teamtailor | pinpoint | gem | breezy | personio | bamboohr | rippling | eightfold | other
  apply_kind: ats          # ats | linkedin_easy_apply | indeed | network | outreach_only
  account: ""              # which email / which site login
  req_id: ""
  documents:
    - assets/resume/resume-primary.pdf
  questions:
    - ""                   # Greenhouse questions from detail ?questions=true; Ashby applicationForm text
  steps:
    - "Open url"
    - "..."
  why_shortlisted: |
    three lines of evidence
  compensation_hint: ""
  deadline: ""             # Greenhouse application_deadline or Himalayas expiryDate
  do_not_apply_yet: true   # apply role flips this when claiming
```

Apply does not POST Greenhouse's application endpoint or Lever's keyed apply endpoint. Lever's questions are on the hosted form. Stop if a required answer is not in the profile.

Done means: a cold apply bot with only this file + candidate.yaml + the PDF can submit.
