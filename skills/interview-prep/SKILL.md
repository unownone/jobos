---
name: interview-prep
description: Build an interview pack from the stored posting and mock from that pack. The server does not write questions and stores no score.
role: prep
tags: [prep]
kind: skill
slug: interview-prep
---

# Interview prep

This is one skill with two modes. "Prep me" builds the pack. "Interview me" mocks from that pack. Prep is not a lane and not a loop. Do not load find, apply, or outreach for this turn.

The server returns excerpts from the stored scraped posting, the matching profile lines, and the gaps between them. Phrase at most six questions, and only from those excerpts. "Keep going" starts another sitting of at most six. Do not add topics that are not in the excerpts. Do not score the person. The server stores no score.

At the end of a sitting, write a debrief and send it as a message that starts with "debrief:". The server appends it to the debrief already on the job. You may draft one forward step — confirm the interview, send a thank-you, or ask for the next conversation — as a message that starts with "draft:". A new draft replaces the unsent body. Send the draft only after the person says so, from the connected mailbox, under the outreach send rules, with the resume PDF on email. Then say "sent" when the send worked or "send failed" when it did not. A successful send clears the draft. A failed send leaves it.

The round type is read from the job. When it has none, ask, and the server saves one of screen, onsite, or later.

If the scraped posting text is missing, stop. Ask the person to store it. Do not invent a posting or questions.

The offer step summarizes the terms stored on the job against the profile. Do not draft a counteroffer.

Do not invent employers, dates, metrics, or a reason for a rejection. Easy Apply stays off.
