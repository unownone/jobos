// @ts-nocheck
export function mountLoopEditor(root) {
  root.id = "app";
  root.classList.add("loop-app");
  root.innerHTML = "<header id=\"top\">\n    <div id=\"switcher\"></div>\n    <p id=\"goal\"></p>\n    <div class=\"top-actions\">\n      <button type=\"button\" class=\"quiet\" id=\"fit\">Fit</button>\n      <button type=\"button\" class=\"quiet\" id=\"undo\">Undo</button>\n      <button type=\"button\" class=\"quiet\" id=\"export\">Export</button>\n      <button type=\"button\" class=\"quiet\" id=\"import-btn\">Import</button>\n      <input id=\"import\" type=\"file\" accept=\"application/json\" hidden>\n    </div>\n  </header>\n  <div id=\"main\">\n    <aside id=\"left\">\n      <p class=\"lede\">Drag a step to move it. Click it to edit the instruction. Delete removes it. Drag an AI task onto the canvas to add one. The agent reads the recipe. This page does not run it.</p>\n      <h2>This loop</h2>\n      <div id=\"step-list\"></div>\n      <h2>AI tasks</h2>\n      <div id=\"task-list\"></div>\n      <h2>Blank steps</h2>\n      <div id=\"add-kind\"></div>\n      <h2>Skills</h2>\n      <input id=\"skill-filter\" placeholder=\"Filter skills\" autocomplete=\"off\">\n      <div id=\"skill-list\"></div>\n      <h2>UI calls</h2>\n      <div id=\"call-list\"></div>\n    </aside>\n    <div id=\"viewport\">\n      <div id=\"world\">\n        <svg id=\"edges\"></svg>\n        <div id=\"nodes\"></div>\n      </div>\n      <div id=\"selection-bar\" hidden>\n        <span id=\"selection-name\"></span>\n        <button type=\"button\" id=\"selection-edit\">Edit</button>\n        <button type=\"button\" class=\"quiet\" id=\"selection-undo\">Undo</button>\n        <button type=\"button\" class=\"danger\" id=\"selection-delete\">Delete</button>\n      </div>\n      <div class=\"nudge\">\n        <button type=\"button\" class=\"quiet\" id=\"pan-left\">Earlier</button>\n        <button type=\"button\" class=\"quiet\" id=\"pan-right\">Later</button>\n      </div>\n      <div class=\"hud\">Drag a step to move it. Drag empty canvas to pan. Earlier and Later move along the loop. Drag a colored port to rewire. Scroll moves along the loop. Ctrl+scroll zooms.</div>\n      <div class=\"zoom\">\n        <button type=\"button\" class=\"quiet\" id=\"zout\" aria-label=\"Zoom out\">−</button>\n        <button type=\"button\" class=\"quiet\" id=\"zin\" aria-label=\"Zoom in\">+</button>\n        <span id=\"zlabel\">100%</span>\n      </div>\n    </div>\n    <aside id=\"right\">\n      <div class=\"tabs\">\n        <button type=\"button\" data-tab=\"step\" class=\"on\">Step</button>\n        <button type=\"button\" data-tab=\"run\">Recipe</button>\n      </div>\n      <div id=\"pane-step\" class=\"pane on\"></div>\n      <div id=\"pane-run\" class=\"pane\">\n        <p class=\"lede\">Hand this to the agent. The agent executes it. Computation stays on the agent.</p>\n        <div class=\"walk-actions\">\n          <button type=\"button\" class=\"primary\" id=\"copy-recipe\">Copy recipe</button>\n        </div>\n        <div id=\"trace\"></div>\n      </div>\n    </aside>\n  </div>\n  <nav id=\"mobile-nav\">\n    <button type=\"button\" data-surface=\"canvas\" class=\"on\">Canvas</button>\n    <button type=\"button\" data-surface=\"add\">Add</button>\n    <button type=\"button\" data-surface=\"edit\">Edit</button>\n  </nav>";
  function q(id) {
    if (id === "app") return root;
    return root.querySelector("#" + CSS.escape(id));
  }

const NODE_W = 214;
const NODE_H = 86;
const SVG_NS = "http://www.w3.org/2000/svg";
const STORE = "jobos-loop-editor-v4";

const SKILLS = [
  { slug: "job-discovery", tag: "source", blurb: "Shortlist jobs and write apply packets. Never apply." },
  { slug: "job-apply", tag: "apply", blurb: "Submit from the packet only." },
  { slug: "job-outreach", tag: "outreach", blurb: "Email and LinkedIn after apply. PDF on email." },
  { slug: "deep-research", tag: "research", blurb: "Company, portal, and people. Leave out shaky facts." },
  { slug: "skill-and-mcp-catalog", tag: "catalog", blurb: "Vet the skills and MCPs this workspace can run." },
  { slug: "agent-session", tag: "agent", blurb: "Lanes, capabilities, and the loop contract." },
  { slug: "playwright-cli", tag: "apply", blurb: "Drive the packet URL in a browser. Apply lane only." },
  { slug: "draft-outreach", tag: "outreach", blurb: "Draft the note. Must not send." },
  { slug: "compose-outreach", tag: "outreach", blurb: "Draft the note. Must not send." },
  { slug: "skill-maintainer", tag: "maintainer", blurb: "Registry and proctor. Not a hunt lane." },
];

const CALLS = [
  { tool: "evaluate_lane", args: "lane" },
  { tool: "ask_session_lanes", args: "" },
  { tool: "set_session_lanes", args: "lanes" },
  { tool: "report_capabilities", args: "browser, email" },
  { tool: "read_skill", args: "slug" },
  { tool: "record_use", args: "skill or mcp" },
  { tool: "recall_memory", args: "worker, track, common" },
  { tool: "read_steers", args: "" },
  { tool: "write_memory", args: "one durable fact" },
  { tool: "list_jobs", args: "" },
  { tool: "get_job", args: "id" },
  { tool: "create_job", args: "posting" },
  { tool: "update_job", args: "status and proof" },
  { tool: "gmail.create_draft", args: "pdf attachment" },
];

const TODAY = {
  find: "Search the next source you have not covered. Dedup, then create_job. Score and write an apply packet for anything you shortlist. Do not submit an application. When that source is done, call next_loop again.",
  apply: "Open the job with get_job. Follow its apply packet in the browser. Then update_job with proof and status applied, and call next_loop.",
  outreach: "Read the outreach skill. Email with the resume PDF attached, or a short LinkedIn note that asks for a chat. No SMS. Record the touch with update_job, then call next_loop.",
};

const TASKS = [
  { title: "Read the brief", instruction: "Read the candidate profile, the steers, and memory for this lane. Use only facts that are there. If a required fact is missing, say which one." },
  { title: "Search", instruction: "Search the source this step names. Use an MCP, a public API, or a public page. Do not open a flow this lane is not allowed to submit." },
  { title: "Check it's new", instruction: "Dedup against the live job list. Match the apply URL, then company + title + location. Create a row only when it is new. Skip a row that is already there." },
  { title: "Research", instruction: "Confirm the posting is live and the company is real. Note red flags. Leave out any fact you cannot source." },
  { title: "Score the match", instruction: "Score the row from 1 to 5 against the frozen profile. A deal-breaker is a no. Do not raise the score to fill a cap." },
  { title: "Write", instruction: "Write the artifact this step names. Use proof from the profile. Do not invent employers, dates, or metrics." },
  { title: "Use the browser", instruction: "Drive the browser only for the steps you were given. If a login, captcha, or question blocks you, stop and name the missing thing." },
  { title: "Draft the email", instruction: "Draft the email and attach the resume PDF. Do not send it unless this recipe says to send." },
  { title: "Write the LinkedIn note", instruction: "Write a short note that asks for a chat. Do not attach a PDF." },
  { title: "Record the result", instruction: "Update the job with the real status and proof. Do not claim a step succeeded if it did not." },
  { title: "Remember a fact", instruction: "Store a durable fact only: a dead board, a portal quirk, or a blocker. Do not store a job description or a transcript." },
  { title: "Ask the human", instruction: "Stop this lane. Tell the human the exact missing thing. Do not guess and continue." },
  { title: "Report back", instruction: "Tell the human what you did, with the ids and the outcome. Then this lane is finished." },
];

const SAMPLES = {
  find: "Skip Hiring Cafe. Do not open LinkedIn Easy Apply. Only shortlist Greenhouse or Lever roles that name the team.",
  apply: "Submit this one application, then stop even if the daily cap allows more. If the form wants a cover letter longer than half a page, leave it blocked for me.",
  outreach: "Email only. Do not send a LinkedIn DM on this run. Leave the Gmail draft for me. The PDF must be attached.",
};

const SCENARIO_FIELDS = [
  { key: "lanesFind", label: "Session includes find", type: "bool", lanes: ["find"] },
  { key: "lanesApply", label: "Session includes apply", type: "bool", lanes: ["apply"] },
  { key: "lanesOutreach", label: "Session includes outreach", type: "bool", lanes: ["outreach"] },
  { key: "browser", label: "Browser connected", type: "bool", lanes: ["find", "apply"] },
  { key: "email", label: "Mailbox connected", type: "bool", lanes: ["outreach"] },
  { key: "catalogStale", label: "Catalog is older than this week", type: "bool", lanes: ["find"] },
  { key: "dealbreaker", label: "Deal-breaker, or someone already said no", type: "bool", lanes: ["find"] },
  { key: "shortlistHit", label: "This hit is worth a packet", type: "bool", lanes: ["find"] },
  { key: "easyApply", label: "Listing is Easy Apply", type: "bool", lanes: ["find"] },
  { key: "sourcesCovered", label: "Platforms in scope are covered", type: "bool", lanes: ["find"] },
  { key: "userFreeze", label: "Human froze the list", type: "bool", lanes: ["find"] },
  { key: "shortlistCount", label: "Shortlist so far", type: "num", lanes: ["find"] },
  { key: "newListing", label: "This listing is new on the board", type: "bool", lanes: ["find"] },
  { key: "hasJob", label: "A job is apply_ready or applying", type: "bool", lanes: ["apply"] },
  { key: "packetOk", label: "Packet has URL and steps", type: "bool", lanes: ["apply"] },
  { key: "needsHuman", label: "Portal needs a human", type: "bool", lanes: ["apply"] },
  { key: "postingDead", label: "Posting is dead", type: "bool", lanes: ["apply"] },
  { key: "appliesToday", label: "Applies already today", type: "num", lanes: ["apply"] },
  { key: "hasOutreach", label: "A job is waiting on a touch", type: "bool", lanes: ["outreach"] },
  { key: "channelEmail", label: "This person has an email", type: "bool", lanes: ["outreach"] },
  { key: "canAttach", label: "Draft tool can attach the PDF", type: "bool", lanes: ["outreach"] },
  { key: "touchesOnPerson", label: "Touches already on this person", type: "num", lanes: ["outreach"] },
  { key: "steerSend", label: "A steer says to send the draft", type: "bool", lanes: ["outreach"] },
];

function node(spec) {
  return {
    id: spec.id,
    kind: spec.kind,
    title: spec.title,
    x: 40 + spec.col * 256,
    y: 36 + spec.row * 150,
    instruction: spec.instruction || "",
    override: "",
    must: spec.must || [],
    skill: spec.skill || null,
    ui: spec.ui || null,
    conditionKey: spec.conditionKey || null,
    condition: spec.condition || "",
    outcome: spec.outcome || null,
    optional: !!spec.optional,
    disabled: false,
    custom: false,
  };
}

function wires(pairs) {
  return pairs.map(([from, port, to]) => ({ id: from + ":" + port + ":" + to, from, to, port }));
}

function shippedLoops() {
  const find = {
    id: "find",
    lane: "find",
    name: "Find",
    shipped: true,
    goal: "A shortlist with reproducible apply packets. No applications.",
    must: [
      "Never Easy Apply.",
      "Never submit a form or create an account in order to apply.",
      "Do not invent employers, dates, or metrics.",
      "Do not fabricate a rejection reason.",
    ],
    caps: { max_shortlist_per_cycle: 12 },
    nodes: [
      node({ id: "f-start", kind: "start", col: 0, row: 0, title: "Start", instruction: "Begin the find loop." }),
      node({ id: "f-eval", kind: "ui", col: 1, row: 0, title: "evaluate_lane", ui: { tool: "evaluate_lane", args: "find" }, instruction: "Call evaluate_lane with find before any search. Then report_capabilities if you have not already. browser is true only when you can drive a real browser." }),
      node({ id: "f-can", kind: "if", col: 2, row: 0, title: "Can find run?", conditionKey: "canFind", condition: "Session includes find, and a browser is connected", instruction: "Find stops without a browser. Do not treat a web search as a substitute for the boards." }),
      node({ id: "f-block", kind: "end", col: 2, row: 1, title: "Blocked", outcome: "blocked", instruction: "Tell the human what is missing. Stop this lane. Do not search and call it discovery." }),
      node({ id: "f-skill", kind: "skill", col: 3, row: 0, title: "job-discovery", skill: { slug: "job-discovery", tag: "source" }, instruction: "You find work. You do not apply. When Hub is up, also pick a tagged source skill for the platform you are about to open." }),
      node({ id: "f-mem", kind: "ui", col: 4, row: 0, title: "recall_memory", ui: { tool: "recall_memory", args: "worker, track, common" }, instruction: "Read memory before the first search. Do not write a memory until you have a durable fact such as a dead board or a portal quirk." }),
      node({ id: "f-steers", kind: "ui", col: 5, row: 0, title: "read_steers", ui: { tool: "read_steers", args: "" }, instruction: "Read steers. A steer is an instruction for this step, not a new prompt you wait on." }),
      node({ id: "f-cat", kind: "if", col: 6, row: 0, title: "Catalog stale?", conditionKey: "catalogStale", condition: "skills-and-mcps.md was not updated this week", instruction: "If the catalog is current, skip the catalog skill and freeze the profile." }),
      node({ id: "f-catalog", kind: "skill", col: 6, row: 1, title: "skill-and-mcp-catalog", skill: { slug: "skill-and-mcp-catalog", tag: "catalog" }, instruction: "Vet license, auth, and whether a tool applies or only discovers. Write the stack you can actually run. Do not install an auto-apply skill into this lane." }),
      node({ id: "f-freeze", kind: "task", col: 7, row: 0, title: "Freeze profile", instruction: "Lock titles, seniority, locations, must-haves, deal-breakers, and daily caps for this cycle. Easy Apply stays off. If the human changes the profile mid-cycle, finish the packet in hand, then re-score discovered and enriching jobs." }),
      node({ id: "f-atcap", kind: "if", col: 7, row: 1, title: "Shortlist already full?", conditionKey: "atCap", condition: "context.shortlist_count is already at max_shortlist_per_cycle", instruction: "Check the cap before you search. Do not write another packet if the cap is already hit." }),
      node({ id: "f-source", kind: "task", col: 8, row: 0, title: "Next source", instruction: "Take the next platform in scope that this loop has not covered. Order: Indeed, LinkedIn Jobs list only, Work at a Startup, Wellfound, Google Jobs plus Greenhouse / Lever / Ashby / Workday dorks, RemoteOK, Hiring Cafe, named marketplaces, then the big-company sites the candidate cares about." }),
      node({ id: "f-search", kind: "task", col: 9, row: 0, title: "Search", instruction: "Search with the best method you actually have: MCP, public API, or public page. On LinkedIn, stay on the list. Do not open Easy Apply." }),
      node({ id: "f-dedup", kind: "ui", col: 10, row: 0, title: "Dedup and create", ui: { tool: "list_jobs / create_job", args: "url, then company + title + location" }, instruction: "Match on apply URL, then company + title + location. If it is new, create_job. If it is already on the board, skip it. Do not treat git ledger files as the live list." }),
      node({ id: "f-new", kind: "if", col: 10, row: 1, title: "New listing?", conditionKey: "newListing", condition: "create_job made a new row", instruction: "If this listing was already on the board, do not research or rewrite it. Go to the cycle check." }),
      node({ id: "f-research", kind: "skill", col: 11, row: 0, title: "deep-research", skill: { slug: "deep-research", tag: "research" }, instruction: "Confirm the posting is live, the company is real, and note red flags. If a fact is shaky, leave it out." }),
      node({ id: "f-veto", kind: "if", col: 12, row: 0, title: "Deal-breaker?", conditionKey: "dealbreaker", condition: "Deal-breaker hit, or someone already said no", instruction: "Veto from the frozen profile only. A no from the company or the user closes the row." }),
      node({ id: "f-close", kind: "task", col: 12, row: 1, title: "Close the row", instruction: "Set status rejected with rejection.by company or user and the remark you were given, or skipped with a real reason. Do not invent a reason." }),
      node({ id: "f-short", kind: "if", col: 13, row: 0, title: "Shortlist?", conditionKey: "shortlistHit", condition: "Score is high enough for a packet", instruction: "Shortlist only if another person could apply from the packet tomorrow. Score 1 to 5. Do not inflate scores to fill the cap." }),
      node({ id: "f-skip", kind: "task", col: 13, row: 1, title: "Skip", instruction: "Set skipped with the reason. Keep the row." }),
      node({ id: "f-packet", kind: "task", col: 14, row: 0, title: "Apply packet", instruction: "Write apply_packet. Exact URL, ATS, account, documents, screening questions, numbered steps, and three evidence lines. do_not_apply_yet stays true. Status apply_ready, or shortlisted if the human wants a gate. A talent network with no job URL is apply_kind network and still gets a packet." }),
      node({ id: "f-easy", kind: "if", col: 15, row: 0, title: "Easy Apply?", conditionKey: "easyApply", condition: "Listing is Easy Apply or one-click submit", instruction: "Easy Apply is not a find action." }),
      node({ id: "f-noreclick", kind: "task", col: 15, row: 1, title: "Do not click", must: ["Do not click Easy Apply."], instruction: "Set apply_kind to linkedin_easy_apply. Leave the row for the apply loop." }),
      node({ id: "f-stop", kind: "if", col: 16, row: 0, title: "Stop the cycle?", conditionKey: "stopFind", condition: "Shortlist cap, platforms covered, or the human froze the list", instruction: "You decide. If the cap is hit, the platforms in scope are covered, or the human froze the list, stop. Otherwise return to Next source and continue. Do not wait for a new human message, and do not ask the website which step is next." }),
      node({ id: "f-done", kind: "end", col: 16, row: 1, title: "Done", outcome: "done", instruction: "Tell the human the shortlisted ids and scores. This lane is finished." }),
    ],
    edges: wires([
      ["f-start", "out", "f-eval"],
      ["f-eval", "out", "f-can"],
      ["f-can", "yes", "f-skill"],
      ["f-can", "no", "f-block"],
      ["f-skill", "out", "f-mem"],
      ["f-mem", "out", "f-steers"],
      ["f-steers", "out", "f-cat"],
      ["f-cat", "yes", "f-catalog"],
      ["f-cat", "no", "f-freeze"],
      ["f-catalog", "out", "f-freeze"],
      ["f-freeze", "out", "f-atcap"],
      ["f-atcap", "yes", "f-done"],
      ["f-atcap", "no", "f-source"],
      ["f-source", "out", "f-search"],
      ["f-search", "out", "f-dedup"],
      ["f-dedup", "out", "f-new"],
      ["f-new", "yes", "f-research"],
      ["f-new", "no", "f-stop"],
      ["f-research", "out", "f-veto"],
      ["f-veto", "yes", "f-close"],
      ["f-veto", "no", "f-short"],
      ["f-close", "out", "f-stop"],
      ["f-short", "yes", "f-packet"],
      ["f-short", "no", "f-skip"],
      ["f-skip", "out", "f-stop"],
      ["f-packet", "out", "f-easy"],
      ["f-easy", "yes", "f-noreclick"],
      ["f-easy", "no", "f-stop"],
      ["f-noreclick", "out", "f-stop"],
      ["f-stop", "yes", "f-done"],
      ["f-stop", "no", "f-source"],
    ]),
  };

  const apply = {
    id: "apply",
    lane: "apply",
    name: "Apply",
    shipped: true,
    goal: "Submit a few high-quality applications from the packet.",
    must: [
      "Follow the packet URL. Do not improvise another posting.",
      "Do not invent experience or metrics.",
      "Save proof before status applied.",
      "Unknown legal or work-auth answers stop the submit.",
    ],
    caps: { max_applies_per_day: 5 },
    nodes: [
      node({ id: "a-start", kind: "start", col: 0, row: 0, title: "Start", instruction: "Begin the apply loop." }),
      node({ id: "a-eval", kind: "ui", col: 1, row: 0, title: "evaluate_lane", ui: { tool: "evaluate_lane", args: "apply" }, instruction: "Call evaluate_lane with apply. Apply needs a browser. If this session does not include apply, ask the human before set_session_lanes." }),
      node({ id: "a-can", kind: "if", col: 2, row: 0, title: "Can apply run?", conditionKey: "canApply", condition: "Session includes apply, and a browser is connected", instruction: "Without a browser, do not submit." }),
      node({ id: "a-block", kind: "end", col: 2, row: 1, title: "Blocked", outcome: "blocked", instruction: "Tell the human what is missing. Do not type an application into chat and call it submitted." }),
      node({ id: "a-skill", kind: "skill", col: 3, row: 0, title: "job-apply", skill: { slug: "job-apply", tag: "apply" }, instruction: "You submit. You do not source. You do not cold-email. When Hub is up, pick the tagged apply skill that matches this packet's ATS or URL." }),
      node({ id: "a-mem", kind: "ui", col: 4, row: 0, title: "Memory and steers", ui: { tool: "recall_memory", args: "company" }, instruction: "Recall memory for this employer. Read steers. Fetch the resume PDF if the packet needs it. If there is no candidate profile, stop for /onboarding." }),
      node({ id: "a-ready", kind: "if", col: 5, row: 0, title: "Job ready?", conditionKey: "hasJob", condition: "An open job is apply_ready or applying", instruction: "Only take apply_ready, or shortlisted if the human approved it." }),
      node({ id: "a-empty", kind: "end", col: 5, row: 1, title: "Nothing to apply", outcome: "blocked", instruction: "Tell the human. If find is also in this session, start that loop. Do not invent a job." }),
      node({ id: "a-claim", kind: "task", col: 6, row: 0, title: "Claim", instruction: "Set owners.apply and status applying before opening a portal." }),
      node({ id: "a-get", kind: "ui", col: 7, row: 0, title: "get_job", ui: { tool: "get_job", args: "id" }, instruction: "Open the job and read the apply packet. The packet is the only URL you may use." }),
      node({ id: "a-packet", kind: "if", col: 8, row: 0, title: "Packet complete?", conditionKey: "packetOk", condition: "Packet has a URL and numbered steps", instruction: "Another person must be able to apply from the packet without this chat." }),
      node({ id: "a-bounce", kind: "task", col: 8, row: 1, title: "Packet incomplete", instruction: "Set apply_blocked to packet incomplete. Do not guess a URL. Hand it back to find." }),
      node({ id: "a-write", kind: "task", col: 9, row: 0, title: "Write the note", must: ["No letter that starts with I am writing to express."], instruction: "Specific to this JD and this company. First line is a fact from the posting or research. Two proof bullets from the resume. Close with availability. Half a page or less. If research is shaky, stay with the JD." }),
      node({ id: "a-play", kind: "skill", col: 10, row: 0, title: "playwright-cli", optional: true, skill: { slug: "playwright-cli", tag: "apply" }, instruction: "Drive the packet URL in order. Upload the named PDF. Answer screening questions from the profile only. Easy Apply is allowed in this lane." }),
      node({ id: "a-human", kind: "if", col: 11, row: 0, title: "Needs a human?", conditionKey: "needsHuman", condition: "Captcha, government ID, OTP, or an unknown work-auth answer", instruction: "Do not guess a legal answer." }),
      node({ id: "a-held", kind: "task", col: 11, row: 1, title: "apply_blocked", instruction: "Set apply_blocked with the exact missing thing. Do not pretend you submitted." }),
      node({ id: "a-dead", kind: "if", col: 12, row: 0, title: "Posting dead?", conditionKey: "postingDead", condition: "The posting is closed or the URL is dead", instruction: "A dead posting goes back to find. Do not hunt for a similar role." }),
      node({ id: "a-expired", kind: "task", col: 12, row: 1, title: "Closed", instruction: "Set closed_expired and tell the find loop." }),
      node({ id: "a-proof", kind: "ui", col: 13, row: 0, title: "Save proof", ui: { tool: "update_job", args: "proof, status applied, outreach_packet" }, instruction: "Record the time, confirmation text or URL, what was uploaded, and the answers. Set status applied. Seed outreach_packet. People can be empty." }),
      node({ id: "a-cap", kind: "if", col: 14, row: 0, title: "Under the daily cap?", conditionKey: "underCap", condition: "Applies today are still under max_applies_per_day", instruction: "Check the cap before you claim. If yes, see whether another job is ready. If no, stop." }),
      node({ id: "a-done", kind: "end", col: 14, row: 1, title: "Done", outcome: "done", instruction: "Stop. Report what was submitted and what is blocked." }),
    ],
    edges: wires([
      ["a-start", "out", "a-eval"],
      ["a-eval", "out", "a-can"],
      ["a-can", "yes", "a-skill"],
      ["a-can", "no", "a-block"],
      ["a-skill", "out", "a-mem"],
      ["a-mem", "out", "a-cap"],
      ["a-cap", "yes", "a-ready"],
      ["a-cap", "no", "a-done"],
      ["a-ready", "yes", "a-claim"],
      ["a-ready", "no", "a-empty"],
      ["a-claim", "out", "a-get"],
      ["a-get", "out", "a-packet"],
      ["a-packet", "yes", "a-write"],
      ["a-packet", "no", "a-bounce"],
      ["a-bounce", "out", "a-cap"],
      ["a-write", "out", "a-play"],
      ["a-play", "out", "a-human"],
      ["a-human", "yes", "a-held"],
      ["a-human", "no", "a-dead"],
      ["a-held", "out", "a-done"],
      ["a-dead", "yes", "a-expired"],
      ["a-dead", "no", "a-proof"],
      ["a-expired", "out", "a-cap"],
      ["a-proof", "out", "a-done"],
    ]),
  };

  const outreach = {
    id: "outreach",
    lane: "outreach",
    name: "Outreach",
    shipped: true,
    goal: "A human conversation. Not a spray. Resume PDF on every email.",
    must: [
      "Attach the resume PDF on every email.",
      "Do not send a naked email if the attachment failed.",
      "Ask for a short chat.",
      "No SMS, WhatsApp, or InMail sequences.",
      "Do not invent a contact.",
    ],
    caps: { max_outreach_touches_per_person: 2 },
    nodes: [
      node({ id: "o-start", kind: "start", col: 0, row: 0, title: "Start", instruction: "Begin the outreach loop." }),
      node({ id: "o-eval", kind: "ui", col: 1, row: 0, title: "evaluate_lane", ui: { tool: "evaluate_lane", args: "outreach" }, instruction: "Call evaluate_lane with outreach. Outreach needs a connected mailbox. A browser is optional. If the lane is not in the session, ask before adding it." }),
      node({ id: "o-can", kind: "if", col: 2, row: 0, title: "Can outreach run?", conditionKey: "canOutreach", condition: "Session includes outreach, and a mailbox is connected", instruction: "Do not send mail you cannot attach a PDF to." }),
      node({ id: "o-block", kind: "end", col: 2, row: 1, title: "Blocked", outcome: "blocked", instruction: "Tell the human what is missing. Stop this lane." }),
      node({ id: "o-skill", kind: "skill", col: 3, row: 0, title: "job-outreach", skill: { slug: "job-outreach", tag: "outreach" }, instruction: "You want a conversation. You do not apply. You do not text. When Hub is up, use a tagged outreach skill for the channel." }),
      node({ id: "o-mem", kind: "ui", col: 4, row: 0, title: "Memory and steers", ui: { tool: "recall_memory", args: "common + outreach" }, instruction: "Recall memory and read steers before sending. Store a person hint only when it would save the next worker a search. Never store an email dump or a token." }),
      node({ id: "o-job", kind: "if", col: 5, row: 0, title: "Job eligible?", conditionKey: "hasOutreach", condition: "outreach_ready, applied, or a network / outreach-only target", instruction: "Default is after applied, or when apply_kind is network or outreach_only." }),
      node({ id: "o-none", kind: "end", col: 5, row: 1, title: "Nothing to send", outcome: "blocked", instruction: "Tell the human. Do not invent a contact." }),
      node({ id: "o-research", kind: "skill", col: 6, row: 0, title: "deep-research", skill: { slug: "deep-research", tag: "research" }, instruction: "People-map mode, unless outreach_packet.people already has URLs. Name a real person." }),
      node({ id: "o-who", kind: "task", col: 7, row: 0, title: "Pick a person", instruction: "Order: recruiter on the posting, hiring manager, teammate in the same function, founder only at a small company. Mega-cap executives are out of scope unless the human asked." }),
      node({ id: "o-channel", kind: "if", col: 8, row: 0, title: "Have an email?", conditionKey: "channelEmail", condition: "A verified email exists for this person", instruction: "Email when you have an address. Otherwise a short LinkedIn note. No other channel." }),
      node({ id: "o-li", kind: "task", col: 8, row: 1, title: "LinkedIn note", instruction: "4 to 7 lines. Ask for a 15-minute chat. No PDF. No InMail blast. Do not scrape the inbox." }),
      node({ id: "o-draft", kind: "skill", col: 9, row: 0, title: "draft-outreach", optional: true, skill: { slug: "draft-outreach", tag: "outreach" }, instruction: "Draft only. This skill must not send. If it is not linked, skip it and write the note yourself." }),
      node({ id: "o-email", kind: "task", col: 10, row: 0, title: "Write the email", instruction: "6 to 10 lines. Subject names the company and the role. Who you are, what you applied to, one proof, ask for a 15-minute chat. Attach the resume PDF." }),
      node({ id: "o-attach", kind: "if", col: 11, row: 0, title: "PDF attached?", conditionKey: "canAttach", condition: "The draft tool can attach the PDF", instruction: "A sent email without the resume is a failed touch." }),
      node({ id: "o-naked", kind: "end", col: 11, row: 1, title: "Do not send", outcome: "blocked", must: ["A sent email without the PDF is a failed touch."], instruction: "Do not send. Mark blocked: attachment. Fix the tool call, then retry." }),
      node({ id: "o-gmail", kind: "ui", col: 12, row: 0, title: "Gmail draft", ui: { tool: "gmail.create_draft", args: "attachments filename, application/pdf, base64" }, instruction: "Create the draft with the PDF attached. Send only if a steer says to send. Otherwise leave the draft." }),
      node({ id: "o-send", kind: "if", col: 13, row: 0, title: "Steer says send?", conditionKey: "steerSend", condition: "A steer says to send this draft", instruction: "Leave the draft if nobody asked to send. Do not send on your own." }),
      node({ id: "o-log", kind: "ui", col: 13, row: 1, title: "Log the touch", ui: { tool: "update_job", args: "touch, people row, status waiting" }, instruction: "Write the people row and the touch. Status waiting until a reply. Every send counts toward the cap." }),
      node({ id: "o-more", kind: "if", col: 14, row: 0, title: "Another touch?", conditionKey: "moreTouches", condition: "This person is still under the touch cap", instruction: "Cap defaults to 2. When the cap is hit, note exhausted and move on. Do not spray." }),
      node({ id: "o-done", kind: "end", col: 14, row: 1, title: "Done", outcome: "done", instruction: "Stop. Report who you wrote and which drafts are waiting." }),
    ],
    edges: wires([
      ["o-start", "out", "o-eval"],
      ["o-eval", "out", "o-can"],
      ["o-can", "yes", "o-skill"],
      ["o-can", "no", "o-block"],
      ["o-skill", "out", "o-mem"],
      ["o-mem", "out", "o-job"],
      ["o-job", "yes", "o-research"],
      ["o-job", "no", "o-none"],
      ["o-research", "out", "o-who"],
      ["o-who", "out", "o-more"],
      ["o-more", "yes", "o-channel"],
      ["o-more", "no", "o-done"],
      ["o-channel", "yes", "o-draft"],
      ["o-channel", "no", "o-li"],
      ["o-draft", "out", "o-email"],
      ["o-email", "out", "o-attach"],
      ["o-attach", "yes", "o-gmail"],
      ["o-attach", "no", "o-naked"],
      ["o-gmail", "out", "o-send"],
      ["o-send", "yes", "o-log"],
      ["o-send", "no", "o-done"],
      ["o-li", "out", "o-log"],
      ["o-log", "out", "o-done"],
    ]),
  };

  return [find, apply, outreach];
}

function defaultScenario() {
  return {
    lanesFind: true,
    lanesApply: true,
    lanesOutreach: true,
    browser: true,
    email: true,
    catalogStale: false,
    dealbreaker: false,
    shortlistHit: true,
    easyApply: false,
    sourcesCovered: true,
    userFreeze: false,
    shortlistCount: 4,
    newListing: true,
    hasJob: true,
    packetOk: true,
    needsHuman: false,
    postingDead: false,
    appliesToday: 0,
    hasOutreach: true,
    channelEmail: true,
    canAttach: true,
    touchesOnPerson: 0,
    steerSend: true,
  };
}

function num(v) {
  const n = Number(v);
  return Number.isFinite(n) ? n : 0;
}

function flag(loop, scenario, key) {
  const s = scenario;
  if (key === "canFind") return !!(s.lanesFind && s.browser);
  if (key === "canApply") return !!(s.lanesApply && s.browser);
  if (key === "canOutreach") return !!(s.lanesOutreach && s.email);
  if (key === "atCap") return num(s.shortlistCount) >= num(loop.caps.max_shortlist_per_cycle);
  if (key === "stopFind") {
    return num(s.shortlistCount) >= num(loop.caps.max_shortlist_per_cycle) || !!s.sourcesCovered || !!s.userFreeze;
  }
  if (key === "underCap") return num(s.appliesToday) < num(loop.caps.max_applies_per_day);
  if (key === "moreTouches") return num(s.touchesOnPerson) < num(loop.caps.max_outreach_touches_per_person);
  return !!s[key];
}

function validate(loop) {
  const problems = [];
  const ids = new Set();
  let starts = 0;
  for (const n of loop.nodes) {
    if (ids.has(n.id)) problems.push("Duplicate id " + n.id);
    ids.add(n.id);
    if (n.kind === "start") starts += 1;
  }
  if (starts !== 1) problems.push(loop.name + " needs one start");
  const outs = {};
  for (const e of loop.edges) {
    if (!ids.has(e.from) || !ids.has(e.to)) problems.push("Dangling wire " + e.id);
    const key = e.from + ":" + e.port;
    if (outs[key]) problems.push("Two wires on " + key);
    outs[key] = true;
    const src = loop.nodes.find((n) => n.id === e.from);
    const dst = loop.nodes.find((n) => n.id === e.to);
    if (src && src.kind === "end") problems.push(src.title + " should not have a wire out");
    if (dst && dst.kind === "start") problems.push("Wire into start");
  }
  for (const n of loop.nodes) {
    if (n.kind === "if") {
      if (!outs[n.id + ":yes"]) problems.push(n.title + " is missing yes");
      if (!outs[n.id + ":no"]) problems.push(n.title + " is missing no");
    } else if (n.kind !== "end" && !outs[n.id + ":out"]) {
      problems.push(n.title + " is missing its out wire");
    }
  }
  return problems;
}

function makePayload(loop, step) {
  const must = [...(loop.must || []), ...(step.must || [])];
  const lines = [];
  if (step.disabled) {
    lines.push("Skip this step. It is turned off in the loop editor.");
  } else {
    if (step.override && step.override.trim()) lines.push("Override (this wins): " + step.override.trim());
    if (step.kind === "skill" && step.skill) {
      lines.push("Call read_skill " + step.skill.slug + " (tag " + step.skill.tag + "). Then record_use.");
    }
    if (step.kind === "ui" && step.ui) {
      lines.push("Call " + step.ui.tool + (step.ui.args ? " (" + step.ui.args + ")." : "."));
    }
    if (step.instruction) lines.push(step.instruction.trim());
    if (must.length) lines.push("Must: " + must.join(" "));
  }
  let status = "running";
  let cont = true;
  if (!step.disabled && step.kind === "end") {
    status = step.outcome === "blocked" ? "blocked" : "done";
    cont = false;
  }
  return {
    loop_id: loop.id,
    lane: loop.lane,
    step_id: step.id,
    title: step.title,
    kind: step.kind,
    status,
    continue: cont,
    instruction: lines.join("\n\n"),
    skill: step.kind === "skill" && step.skill ? { slug: step.skill.slug, tag: step.skill.tag, override: step.override || "" } : null,
    ui: step.kind === "ui" && step.ui ? { tool: step.ui.tool, args: step.ui.args || "" } : null,
    must: step.disabled ? [] : must,
    branch: null,
  };
}

function choosePort(loop, step, scenario) {
  if (step.disabled) return step.kind === "if" ? "yes" : "out";
  if (step.kind === "if") return flag(loop, scenario, step.conditionKey) ? "yes" : "no";
  return "out";
}

function take(loop, scenario, ctx) {
  if (ctx.done) return;
  if (!ctx.pending) {
    ctx.done = true;
    ctx.status = "blocked";
    ctx.reason = "unwired";
    ctx.trace.push({
      loop_id: loop.id,
      lane: loop.lane,
      step_id: "",
      title: "Unwired",
      kind: "end",
      status: "blocked",
      continue: false,
      instruction: "This loop has no wire to the next step. The agent would block here.",
      skill: null,
      ui: null,
      must: [],
      branch: null,
    });
    return;
  }
  const step = loop.nodes.find((n) => n.id === ctx.pending);
  if (!step) {
    ctx.done = true;
    ctx.status = "blocked";
    ctx.reason = "unwired";
    return;
  }
  if (ctx.seen.has(step.id)) {
    const again = makePayload(loop, step);
    again.status = "running";
    again.continue = true;
    again.instruction = "Return to \"" + step.title + "\" and continue. You decide that. Do not ask the website which step is next.\n\n" + again.instruction;
    ctx.trace.push(again);
    ctx.done = true;
    ctx.status = "running";
    ctx.reason = "cycle";
    return;
  }
  ctx.seen.add(step.id);
  const payload = makePayload(loop, step);
  ctx.trace.push(payload);
  if (payload.status !== "running") {
    ctx.done = true;
    ctx.status = payload.status;
    ctx.reason = payload.status;
    return;
  }
  const port = choosePort(loop, step, scenario);
  payload.branch = port;
  if (step.kind === "if" && !step.disabled) {
    payload.instruction = (port === "yes" ? "Take YES. " : "Take NO. ") + (step.condition || step.title) + "\n\n" + payload.instruction;
  }
  const edge = loop.edges.find((e) => e.from === step.id && e.port === port);
  if (!edge) {
    payload.status = "blocked";
    payload.continue = false;
    payload.instruction += "\n\nThe " + port + " wire from \"" + step.title + "\" is missing. Fix the loop before an agent runs it.";
    ctx.done = true;
    ctx.status = "blocked";
    ctx.reason = "unwired";
    return;
  }
  ctx.hops.push({ from: step.id, port, to: edge.to });
  ctx.pending = edge.to;
}

function freshWalk(loop) {
  const start = loop.nodes.find((n) => n.kind === "start");
  const edge = start && loop.edges.find((e) => e.from === start.id && e.port === "out");
  return { pending: edge ? edge.to : null, trace: [], hops: [], seen: new Set(), done: false, status: "running", reason: "" };
}

function walkAll(loop, scenario) {
  const ctx = freshWalk(loop);
  let guard = 0;
  while (!ctx.done && guard < 40) {
    take(loop, scenario, ctx);
    guard += 1;
  }
  return ctx;
}

function removeNode(loop, id) {
  const step = loop.nodes.find((n) => n.id === id);
  if (!step || step.kind === "start") return false;
  const incoming = loop.edges.filter((e) => e.to === id);
  const outgoing = loop.edges.filter((e) => e.from === id);
  loop.edges = loop.edges.filter((e) => e.from !== id && e.to !== id);
  if (outgoing.length === 1) {
    for (const edge of incoming) {
      if (edge.from === outgoing[0].to) continue;
      loop.edges = loop.edges.filter((e) => !(e.from === edge.from && e.port === edge.port));
      loop.edges.push({ id: uid(), from: edge.from, to: outgoing[0].to, port: edge.port });
    }
  }
  loop.nodes = loop.nodes.filter((n) => n.id !== id);
  return true;
}

function selfCheck() {
  const problems = [];
  const loops = shippedLoops();
  const scenario = defaultScenario();
  for (const loop of loops) {
    for (const problem of validate(loop)) problems.push(loop.id + ": " + problem);
    const walk = walkAll(loop, scenario);
    if (walk.status !== "done") problems.push(loop.id + " happy path " + walk.status + " " + walk.reason);
  }
  const find = shippedLoops()[0];
  const noBrowser = walkAll(find, { ...scenario, browser: false });
  if (noBrowser.status !== "blocked" || !noBrowser.trace.some((t) => t.step_id === "f-block")) problems.push("find without browser should block");
  const easy = walkAll(find, { ...scenario, easyApply: true });
  if (!easy.trace.some((t) => t.step_id === "f-noreclick")) problems.push("easy apply branch missed");
  const veto = walkAll(find, { ...scenario, dealbreaker: true });
  if (veto.trace.some((t) => t.step_id === "f-packet")) problems.push("veto still wrote a packet");
  const stale = walkAll(find, { ...scenario, catalogStale: true });
  if (!stale.trace.some((t) => t.step_id === "f-catalog")) problems.push("stale catalog skipped the catalog skill");
  const cycled = walkAll(find, { ...scenario, sourcesCovered: false, shortlistCount: 1, userFreeze: false });
  if (cycled.reason !== "cycle") problems.push("expected a loop back, got " + cycled.reason);
  const steered = structuredClone(find);
  steered.nodes.find((n) => n.id === "f-search").override = "Skip Hiring Cafe.";
  const steeredWalk = walkAll(steered, scenario);
  const search = steeredWalk.trace.find((t) => t.step_id === "f-search");
  if (!search || !search.instruction.includes("Skip Hiring Cafe.")) problems.push("override did not reach the steer");
  const bridged = structuredClone(find);
  removeNode(bridged, "f-steers");
  if (!bridged.edges.some((e) => e.from === "f-mem" && e.to === "f-cat")) problems.push("delete did not pull the wires together");
  if (walkAll(bridged, scenario).status !== "done") problems.push("find broke after deleting a straight step");

  const apply = shippedLoops()[1];
  const held = walkAll(apply, { ...scenario, needsHuman: true });
  if (!held.trace.some((t) => t.step_id === "a-held") || held.trace.some((t) => t.step_id === "a-proof")) problems.push("human gate still submitted");
  const noJob = walkAll(apply, { ...scenario, hasJob: false });
  if (noJob.status !== "blocked") problems.push("empty apply queue should block");

  const outreach = shippedLoops()[2];
  const naked = walkAll(outreach, { ...scenario, canAttach: false });
  if (naked.status !== "blocked" || !naked.trace.some((t) => t.step_id === "o-naked")) problems.push("naked email was not blocked");
  const linkedin = walkAll(outreach, { ...scenario, channelEmail: false });
  if (!linkedin.trace.some((t) => t.step_id === "o-li") || linkedin.trace.some((t) => t.step_id === "o-gmail")) problems.push("linkedin branch missed");
  const atTouchCap = walkAll(outreach, { ...scenario, touchesOnPerson: 2 });
  if (atTouchCap.trace.some((t) => t.step_id === "o-gmail")) problems.push("outreach sent after the touch cap");
  const draftOnly = walkAll(outreach, { ...scenario, steerSend: false });
  if (draftOnly.trace.some((t) => t.step_id === "o-log")) problems.push("draft-only still logged a send");
  const dropped = structuredClone(outreach);
  removeNode(dropped, "o-draft");
  if (!dropped.edges.some((e) => e.from === "o-channel" && e.port === "yes" && e.to === "o-email")) problems.push("optional skill delete did not rewire");
  if (walkAll(dropped, scenario).trace.some((t) => t.step_id === "o-draft")) problems.push("deleted skill still ran");
  const fullCap = walkAll(find, { ...scenario, shortlistCount: 12 });
  if (fullCap.trace.some((t) => t.step_id === "f-search")) problems.push("find searched after the shortlist cap");
  const dup = walkAll(find, { ...scenario, newListing: false });
  if (dup.trace.some((t) => t.step_id === "f-research")) problems.push("duplicate listing still went to research");

  const applyCap = walkAll(apply, { ...scenario, appliesToday: 5 });
  if (applyCap.trace.some((t) => t.step_id === "a-claim")) problems.push("apply claimed after the daily cap");

  const recipe = compileRecipe(shippedLoops()[0]);
  if (!recipe.full.includes("You execute it")) problems.push("recipe is not an agent instruction");
  if (!recipe.full.includes("You decide")) problems.push("recipe decides a branch for the agent");
  if (!recipe.full.includes("job-discovery")) problems.push("recipe dropped the find skill");
  if (!recipe.full.includes("Begin at")) problems.push("recipe does not begin at Start");
  if (recipe.full.includes("Take YES")) problems.push("recipe still computes a branch");
  return problems;
}

function uid() {
  return "n" + Math.random().toString(36).slice(2, 8);
}

function active() {
  return state.loops.find((l) => l.id === state.activeId) || state.loops[0];
}

function byId(id) {
  return active().nodes.find((n) => n.id === id) || null;
}

function subtitle(step) {
  if (step.disabled) return "Off — skipped";
  if (step.kind === "skill" && step.skill) return step.skill.slug + " · " + step.skill.tag;
  if (step.kind === "ui" && step.ui) return step.ui.tool;
  if (step.kind === "if") return step.condition || "yes / no";
  if (step.kind === "end") return step.outcome === "blocked" ? "Stop blocked" : "Stop done";
  const text = (step.instruction || "").split(". ")[0];
  return text.length > 78 ? text.slice(0, 76) + "…" : text;
}

function kindLabel(kind) {
  if (kind === "ui") return "UI call";
  if (kind === "if") return "If";
  if (kind === "skill") return "Skill";
  if (kind === "task") return "Task";
  if (kind === "end") return "End";
  return "Start";
}

function canon(loop) {
  return JSON.stringify({
    name: loop.name,
    goal: loop.goal,
    must: loop.must,
    caps: loop.caps,
    nodes: loop.nodes.map((n) => ({
      id: n.id, kind: n.kind, title: n.title, x: n.x, y: n.y,
      instruction: n.instruction, override: n.override, must: n.must,
      skill: n.skill, ui: n.ui, conditionKey: n.conditionKey, condition: n.condition,
      outcome: n.outcome, optional: n.optional, disabled: n.disabled,
    })),
    edges: loop.edges.map((e) => ({ from: e.from, to: e.to, port: e.port })),
  });
}

function isDirty(loop) {
  if (!loop.shipped) return true;
  const fresh = shippedLoops().find((item) => item.id === loop.id);
  return canon(loop) !== canon(fresh);
}

function portXY(step, port) {
  if (port === "in") return { x: step.x, y: step.y + NODE_H / 2 };
  if (port === "yes") return { x: step.x + NODE_W, y: step.y + 28 };
  if (port === "no") return { x: step.x + NODE_W, y: step.y + 62 };
  return { x: step.x + NODE_W, y: step.y + NODE_H / 2 };
}

function curve(p1, p2, back) {
  if (back) {
    const y = Math.max(p1.y, p2.y) + 86;
    return "M " + p1.x + " " + p1.y + " C " + p1.x + " " + y + ", " + p2.x + " " + y + ", " + p2.x + " " + p2.y;
  }
  const dx = Math.max(48, Math.abs(p2.x - p1.x) * 0.45);
  return "M " + p1.x + " " + p1.y + " C " + (p1.x + dx) + " " + p1.y + ", " + (p2.x - dx) + " " + p2.y + ", " + p2.x + " " + p2.y;
}

function clientToWorld(cx, cy) {
  const rect = viewport.getBoundingClientRect();
  return {
    x: (cx - rect.left - state.cam.x) / state.cam.k,
    y: (cy - rect.top - state.cam.y) / state.cam.k,
  };
}

function snap(v) {
  return Math.round(v / 8) * 8;
}

function applyCam() {
  world.style.transform = "translate(" + state.cam.x + "px," + state.cam.y + "px) scale(" + state.cam.k + ")";
  const label = q("zlabel");
  if (label) label.textContent = Math.round(state.cam.k * 100) + "%";
}

function snapshot() {
  return JSON.stringify({ loops: state.loops, activeId: state.activeId, scenario: state.scenario });
}

function pushHistory() {
  state.past.push(snapshot());
  if (state.past.length > 60) state.past.shift();
  state.future = [];
}

function restore(raw) {
  const data = JSON.parse(raw);
  state.loops = data.loops;
  state.activeId = data.activeId;
  state.scenario = Object.assign(defaultScenario(), data.scenario || {});
  state.selected = null;
  state.walk = null;
  paint({ scenario: true });
}

function undo() {
  if (!state.past.length) return;
  state.future.push(snapshot());
  restore(state.past.pop());
}

let persistTimer = 0;
function persistSoon() {
  renderRecipe();
  clearTimeout(persistTimer);
  persistTimer = setTimeout(() => {
    try {
      localStorage.setItem(STORE, JSON.stringify({ loops: state.loops, activeId: state.activeId, scenario: state.scenario }));
    } catch (err) { /* private mode */ }
  }, 200);
}

function loadStore() {
  try {
    const raw = JSON.parse(localStorage.getItem(STORE) || "null");
    if (!raw || !Array.isArray(raw.loops) || !raw.loops.length) return null;
    if (!raw.loops.every((loop) => Array.isArray(loop.nodes) && Array.isArray(loop.edges))) return null;
    return raw;
  } catch (err) {
    return null;
  }
}

function viewCenter() {
  const rect = viewport.getBoundingClientRect();
  return clientToWorld(rect.left + rect.width / 2, rect.top + rect.height / 2);
}

function blankNode(partial, x, y) {
  const id = uid();
  return Object.assign({
    id,
    kind: "task",
    title: "New task",
    x: snap(x),
    y: snap(y),
    instruction: "Say exactly what the agent must do on this step.",
    override: "",
    must: [],
    skill: null,
    ui: null,
    conditionKey: null,
    condition: "",
    outcome: null,
    optional: false,
    disabled: false,
    custom: true,
  }, partial, { id: partial.id || id, x: snap(x), y: snap(y), custom: true });
}

function addNode(partial, at) {
  pushHistory();
  const point = at || viewCenter();
  const nudge = (state.addNudge % 5) * 18;
  state.addNudge += 1;
  const step = blankNode(partial, point.x - NODE_W / 2 + nudge, point.y - 20 + nudge);
  if (step.kind === "if" && !step.conditionKey) {
    step.conditionKey = "custom_" + step.id;
    step.condition = step.condition || "the condition you name is true";
    state.scenario[step.conditionKey] = true;
  }
  active().nodes.push(step);
  state.selected = { type: "node", id: step.id };
  state.tab = "step";
  state.walk = null;
  paint({ scenario: true });
  ensureVisible(step);
  setSurface("canvas");
}

function paletteNode(data, at) {
  if (data.type === "task" && data.title) {
    addNode({ kind: "task", title: data.title, instruction: data.instruction }, at);
    return;
  }
  if (data.type === "skill") {
    addNode({
      kind: "skill",
      title: data.slug,
      instruction: data.blurb + " Follow the skill. The steer above wins on conflict.",
      skill: { slug: data.slug, tag: data.tag },
    }, at);
    return;
  }
  if (data.type === "ui") {
    addNode({
      kind: "ui",
      title: data.tool,
      instruction: "Call this and use the result before the next step.",
      ui: { tool: data.tool, args: data.args || "" },
    }, at);
    return;
  }
  if (data.type === "if") {
    addNode({ kind: "if", title: "Condition", instruction: "Say what yes and no mean. The agent decides. This page does not." }, at);
    return;
  }
  if (data.type === "end") {
    addNode({ kind: "end", title: "Stop", outcome: "done", instruction: "This lane is finished. Tell the human what you did." }, at);
    return;
  }
  addNode({ kind: "task", title: "New task" }, at);
}

const saved = loadStore();
const state = {
  loops: saved ? saved.loops : shippedLoops(),
  activeId: saved && saved.activeId ? saved.activeId : "find",
  scenario: Object.assign(defaultScenario(), saved && saved.scenario ? saved.scenario : {}),
  selected: null,
  tab: "step",
  cam: { x: 28, y: 96, k: 1 },
  walk: null,
  past: [],
  future: [],
  addNudge: 0,
  wire: null,
  surface: "canvas",
};
if (!state.loops.some((l) => l.id === state.activeId)) state.activeId = state.loops[0].id;

const viewport = q("viewport");
const world = q("world");
let gesture = null;

function renderSwitcher() {
  const root = q("switcher");
  root.replaceChildren();
  for (const loop of state.loops) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.textContent = loop.name;
    btn.classList.toggle("on", loop.id === state.activeId);
    btn.classList.toggle("dirty", isDirty(loop));
    btn.addEventListener("click", () => {
      state.activeId = loop.id;
      state.selected = null;
      state.walk = null;
      state.cam = { x: 28, y: 96, k: 1 };
      state.tab = "step";
      paint({ scenario: true });
    });
    root.appendChild(btn);
  }
}

function renderGoal() {
  const loop = active();
  const problems = validate(loop);
  const goal = q("goal");
  goal.textContent = problems.length ? problems[0] : loop.goal;
  goal.style.color = problems.length ? "var(--bad)" : "var(--muted)";
}

function buildNode(step) {
  const el = document.createElement("div");
  el.className = "node";
  el.dataset.id = step.id;
  el.tabIndex = 0;
  const kicker = document.createElement("div");
  kicker.className = "kicker";
  const kind = document.createElement("span");
  kind.className = "kicker-kind";
  const extra = document.createElement("span");
  extra.className = "kicker-extra";
  kicker.append(kind, extra);
  const title = document.createElement("div");
  title.className = "node-title";
  const sub = document.createElement("div");
  sub.className = "node-sub";
  el.append(kicker, title, sub);
  const ports = step.kind === "end" ? ["in"] : step.kind === "start" ? ["out"] : step.kind === "if" ? ["in", "yes", "no"] : ["in", "out"];
  for (const port of ports) {
    const dot = document.createElement("div");
    dot.className = "port " + port;
    dot.dataset.port = port;
    el.appendChild(dot);
  }
  if (step.kind === "if") {
    const yes = document.createElement("div");
    yes.className = "port-label yes";
    yes.textContent = "yes";
    const no = document.createElement("div");
    no.className = "port-label no";
    no.textContent = "no";
    el.append(yes, no);
  }
  const del = document.createElement("button");
  del.type = "button";
  del.className = "node-delete";
  del.textContent = "Delete";
  del.addEventListener("pointerdown", (e) => {
    e.stopPropagation();
  });
  del.addEventListener("click", (e) => {
    e.stopPropagation();
    const id = del.closest(".node").dataset.id;
    state.selected = { type: "node", id };
    deleteSelection();
  });
  el.appendChild(del);
  return el;
}

function onPath(id) {
  if (!state.walk) return false;
  if (state.walk.trace.some((t) => t.step_id === id)) return true;
  return state.walk.hops.some((h) => h.from === id || h.to === id);
}

function updateNode(el, step) {
  el.style.left = step.x + "px";
  el.style.top = step.y + "px";
  el.dataset.kind = step.kind;
  el.dataset.outcome = step.outcome || "";
  el.className = "node kind-" + step.kind
    + (state.selected && state.selected.type === "node" && state.selected.id === step.id ? " selected" : "")
    + (step.disabled ? " is-off" : "")
    + (state.walk && state.walk.trace.length && state.walk.trace[state.walk.trace.length - 1].step_id === step.id ? " is-current" : "")
    + (state.walk && !state.walk.done && state.walk.pending === step.id ? " is-next" : "")
    + (state.walk && !onPath(step.id) && state.walk.pending !== step.id ? " dim" : "");
  el.querySelector(".kicker-kind").textContent = kindLabel(step.kind);
  const bits = [];
  if (step.optional) bits.push("optional");
  if (step.disabled) bits.push("off");
  if (step.override && step.override.trim()) bits.push("steered");
  el.querySelector(".kicker-extra").textContent = bits.join(" · ");
  el.querySelector(".node-title").textContent = step.title;
  el.querySelector(".node-sub").textContent = subtitle(step);
  el.setAttribute("aria-label", kindLabel(step.kind) + " " + step.title);
  el.title = step.instruction || step.title;
}

function syncNodes() {
  const root = q("nodes");
  const seen = new Set();
  for (const step of active().nodes) {
    seen.add(step.id);
    let el = root.querySelector('.node[data-id="' + CSS.escape(step.id) + '"]');
    if (!el || el.dataset.kind !== step.kind) {
      const fresh = buildNode(step);
      if (el) el.replaceWith(fresh);
      else root.appendChild(fresh);
      el = fresh;
    }
    updateNode(el, step);
  }
  for (const el of [...root.children]) {
    if (!seen.has(el.dataset.id)) el.remove();
  }
}

function drawEdges() {
  const svg = q("edges");
  svg.replaceChildren();
  const taken = new Set((state.walk ? state.walk.hops : []).map((h) => h.from + ":" + h.port + ":" + h.to));
  for (const edge of active().edges) {
    const a = byId(edge.from);
    const b = byId(edge.to);
    if (!a || !b) continue;
    const p1 = portXY(a, edge.port);
    const p2 = portXY(b, "in");
    const back = b.x < a.x - 40;
    const d = curve(p1, p2, back);
    const hit = document.createElementNS(SVG_NS, "path");
    hit.setAttribute("d", d);
    hit.dataset.edge = edge.id;
    hit.setAttribute("class", "wire-hit");
    svg.appendChild(hit);
    const path = document.createElementNS(SVG_NS, "path");
    path.setAttribute("d", d);
    const classes = ["wire"];
    if (taken.has(edge.from + ":" + edge.port + ":" + edge.to)) classes.push("taken");
    if (back) classes.push("back");
    if (state.selected && state.selected.type === "edge" && state.selected.id === edge.id) classes.push("selected");
    path.setAttribute("class", classes.join(" "));
    svg.appendChild(path);
    if (edge.port === "yes" || edge.port === "no" || back) {
      const label = document.createElementNS(SVG_NS, "text");
      label.setAttribute("class", "wire-label");
      label.textContent = back ? "again" : edge.port;
      if (back) {
        label.setAttribute("x", (p1.x + p2.x) / 2);
        label.setAttribute("y", Math.max(p1.y, p2.y) + 78);
      } else {
        label.setAttribute("x", (p1.x + p2.x) / 2);
        label.setAttribute("y", (p1.y + p2.y) / 2 - 6);
      }
      svg.appendChild(label);
    }
  }
  if (state.wire) {
    const preview = document.createElementNS(SVG_NS, "path");
    preview.setAttribute("d", curve(state.wire.fromXY, state.wire.toXY, false));
    preview.setAttribute("class", "wire preview");
    svg.appendChild(preview);
  }
}

function field(label, control) {
  const wrap = document.createElement("label");
  wrap.className = "field";
  const span = document.createElement("span");
  span.textContent = label;
  wrap.append(span, control);
  return wrap;
}

function armOnce(el) {
  let armed = false;
  el.addEventListener("focus", () => {
    if (armed) return;
    armed = true;
    pushHistory();
  });
  el.addEventListener("blur", () => { armed = false; });
}

function refreshPreview() {
  const pre = q("steer-preview");
  if (!pre || !state.selected || state.selected.type !== "node") return;
  const step = byId(state.selected.id);
  if (!step) return;
  pre.textContent = makePayload(active(), step).instruction;
}

function renderMust(list, host) {
  host.replaceChildren();
  list.forEach((text, index) => {
    const row = document.createElement("div");
    row.className = "must-row";
    const span = document.createElement("span");
    span.textContent = text;
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "quiet";
    btn.textContent = "Remove";
    btn.addEventListener("click", () => {
      pushHistory();
      list.splice(index, 1);
      renderMust(list, host);
      refreshPreview();
      persistSoon();
      syncNodes();
    });
    row.append(span, btn);
    host.appendChild(row);
  });
}

function renderInspector() {
  const root = q("pane-step");
  root.replaceChildren();
  const loop = active();
  const selected = state.selected;
  if (!selected) {
    renderLoopSettings(root, loop);
    return;
  }
  if (selected.type === "edge") {
    const edge = loop.edges.find((e) => e.id === selected.id);
    const title = document.createElement("h2");
    title.textContent = edge ? "Wire" : "Missing wire";
    root.appendChild(title);
    if (!edge) return;
    const p = document.createElement("p");
    p.className = "lede";
    const from = byId(edge.from);
    const to = byId(edge.to);
    p.textContent = (from ? from.title : edge.from) + "  →  " + edge.port + "  →  " + (to ? to.title : edge.to);
    const del = document.createElement("button");
    del.type = "button";
    del.className = "danger";
    del.textContent = "Delete wire";
    del.addEventListener("click", deleteSelection);
    root.append(p, del);
    return;
  }
  const step = byId(selected.id);
  if (!step) {
    renderLoopSettings(root, loop);
    return;
  }
  const back = document.createElement("button");
  back.type = "button";
  back.className = "quiet";
  back.textContent = "Loop settings";
  back.addEventListener("click", () => {
    state.selected = null;
    renderInspector();
    syncNodes();
  });
  const kicker = document.createElement("p");
  kicker.className = "section-label";
  kicker.textContent = kindLabel(step.kind) + (step.optional ? " · optional" : "");
  const title = document.createElement("input");
  title.type = "text";
  title.value = step.title;
  armOnce(title);
  title.addEventListener("input", () => {
    step.title = title.value;
    updateNode(root.querySelector('.node[data-id="' + CSS.escape(step.id) + '"]'), step);
    persistSoon();
    renderSwitcher();
    renderStepList();
    updateSelectionBar();
  });
  root.append(back, kicker, field("Title", title));
  if (step.kind !== "start") {
    const del = document.createElement("button");
    del.type = "button";
    del.className = "danger";
    del.textContent = step.kind === "if" ? "Delete If" : "Delete step";
    del.addEventListener("click", deleteSelection);
    const hint = document.createElement("p");
    hint.className = "lede";
    hint.style.margin = "0 0 12px";
    hint.textContent = step.kind === "if"
      ? "Deleting an If drops both branches. Wire the previous step yourself."
      : "Deleting a step in a straight line pulls the wires together.";
    root.append(del, hint);
  }

  if (step.kind !== "start" && step.kind !== "end") {
    const enabled = document.createElement("input");
    enabled.type = "checkbox";
    enabled.checked = !step.disabled;
    enabled.addEventListener("change", () => {
      pushHistory();
      step.disabled = !enabled.checked;
      state.walk = null;
      syncNodes();
      drawEdges();
      renderTrace();
      persistSoon();
    });
    const row = document.createElement("label");
    row.className = "check";
    row.append(enabled, document.createTextNode("On — the agent runs this step"));
    root.appendChild(row);
  }

  const instruction = document.createElement("textarea");
  instruction.value = step.instruction;
  armOnce(instruction);
  instruction.addEventListener("input", () => {
    step.instruction = instruction.value;
    refreshPreview();
    updateNode(root.querySelector('.node[data-id="' + CSS.escape(step.id) + '"]'), step);
    persistSoon();
  });
  root.appendChild(field("What the agent must do", instruction));

  if (step.kind !== "end") {
    const override = document.createElement("textarea");
    override.value = step.override;
    override.placeholder = SAMPLES[loop.lane] || "Add a steer for this step.";
    armOnce(override);
    override.addEventListener("input", () => {
      step.override = override.value;
      refreshPreview();
      updateNode(root.querySelector('.node[data-id="' + CSS.escape(step.id) + '"]'), step);
      persistSoon();
      renderSwitcher();
    });
    const overrideLabel = step.kind === "skill"
      ? "Prompt override — passed with the skill load. This wins."
      : "Steer — extra instruction. This wins over the step text.";
    root.appendChild(field(overrideLabel, override));
    const sample = document.createElement("button");
    sample.type = "button";
    sample.className = "quiet";
    sample.textContent = "Insert a sample steer";
    sample.addEventListener("click", () => {
      pushHistory();
      step.override = SAMPLES[loop.lane] || "Be specific. Do not invent.";
      state.tab = "step";
      renderInspector();
      syncNodes();
      persistSoon();
    });
    root.appendChild(sample);
  }

  if (step.kind === "skill") {
    const select = document.createElement("select");
    for (const skill of SKILLS) {
      const opt = document.createElement("option");
      opt.value = skill.slug;
      opt.textContent = skill.slug + " · " + skill.tag;
      select.appendChild(opt);
    }
    if (step.skill && !SKILLS.some((s) => s.slug === step.skill.slug)) {
      const opt = document.createElement("option");
      opt.value = step.skill.slug;
      opt.textContent = step.skill.slug;
      select.appendChild(opt);
    }
    select.value = step.skill ? step.skill.slug : SKILLS[0].slug;
    select.addEventListener("change", () => {
      pushHistory();
      const skill = SKILLS.find((s) => s.slug === select.value) || { slug: select.value, tag: "custom" };
      const previous = step.skill ? step.skill.slug : "";
      step.skill = { slug: skill.slug, tag: skill.tag };
      if (step.title === previous) step.title = skill.slug;
      renderInspector();
      syncNodes();
      persistSoon();
    });
    root.appendChild(field("Skill to load", select));
  }

  if (step.kind === "ui") {
    const select = document.createElement("select");
    for (const call of CALLS) {
      const opt = document.createElement("option");
      opt.value = call.tool;
      opt.textContent = call.tool;
      select.appendChild(opt);
    }
    if (step.ui && !CALLS.some((c) => c.tool === step.ui.tool)) {
      const opt = document.createElement("option");
      opt.value = step.ui.tool;
      opt.textContent = step.ui.tool;
      select.appendChild(opt);
    }
    select.value = step.ui ? step.ui.tool : CALLS[0].tool;
    select.addEventListener("change", () => {
      pushHistory();
      const call = CALLS.find((c) => c.tool === select.value) || { tool: select.value, args: "" };
      step.ui = { tool: call.tool, args: call.args };
      if (CALLS.some((c) => c.tool === step.title) || step.title === "New task") step.title = call.tool;
      renderInspector();
      syncNodes();
    });
    const args = document.createElement("input");
    args.type = "text";
    args.value = step.ui ? step.ui.args || "" : "";
    armOnce(args);
    args.addEventListener("input", () => {
      step.ui = step.ui || { tool: "tool", args: "" };
      step.ui.args = args.value;
      refreshPreview();
      persistSoon();
    });
    root.append(field("UI call", select), field("Arguments", args));
  }

  if (step.kind === "if") {
    const condition = document.createElement("input");
    condition.type = "text";
    condition.value = step.condition;
    armOnce(condition);
    condition.addEventListener("input", () => {
      step.condition = condition.value;
      updateNode(root.querySelector('.node[data-id="' + CSS.escape(step.id) + '"]'), step);
      persistSoon();
    });
    root.appendChild(field("Yes when", condition));
    if (step.custom) {
      const note = document.createElement("p");
      note.className = "lede";
      note.textContent = "The agent reads YES when, then chooses. Green is yes. Red is no.";
      root.appendChild(note);
    }
  }

  if (step.kind === "end") {
    const select = document.createElement("select");
    for (const outcome of ["done", "blocked"]) {
      const opt = document.createElement("option");
      opt.value = outcome;
      opt.textContent = outcome;
      select.appendChild(opt);
    }
    select.value = step.outcome || "done";
    select.addEventListener("change", () => {
      pushHistory();
      step.outcome = select.value;
      syncNodes();
      refreshPreview();
      persistSoon();
    });
    root.appendChild(field("Stop as", select));
  }

  const mustHost = document.createElement("div");
  renderMust(step.must, mustHost);
  const mustAdd = document.createElement("input");
  mustAdd.type = "text";
  mustAdd.placeholder = "Add a hard rule";
  const mustBtn = document.createElement("button");
  mustBtn.type = "button";
  mustBtn.className = "quiet";
  mustBtn.textContent = "Add rule";
  mustBtn.addEventListener("click", () => {
    const text = mustAdd.value.trim();
    if (!text) return;
    pushHistory();
    step.must.push(text);
    mustAdd.value = "";
    renderMust(step.must, mustHost);
    refreshPreview();
    persistSoon();
  });
  const mustLabel = document.createElement("p");
  mustLabel.className = "section-label";
  mustLabel.textContent = "Hard rules on this step";
  root.append(mustLabel, mustHost, field("New rule", mustAdd), mustBtn);

  const previewLabel = document.createElement("p");
  previewLabel.className = "section-label";
  previewLabel.textContent = "Steer the agent receives";
  previewLabel.style.marginTop = "14px";
  const pre = document.createElement("pre");
  pre.id = "steer-preview";
  pre.textContent = makePayload(loop, step).instruction;
  root.append(previewLabel, pre);
}

function renderLoopSettings(root, loop) {
  const h = document.createElement("h2");
  h.textContent = loop.name;
  const name = document.createElement("input");
  name.type = "text";
  name.value = loop.name;
  armOnce(name);
  name.addEventListener("input", () => {
    loop.name = name.value || "Loop";
    renderSwitcher();
    persistSoon();
  });
  const goal = document.createElement("textarea");
  goal.value = loop.goal;
  armOnce(goal);
  goal.addEventListener("input", () => {
    loop.goal = goal.value;
    renderGoal();
    persistSoon();
  });
  root.append(h, field("Name", name), field("Goal", goal));
  const mustHost = document.createElement("div");
  renderMust(loop.must, mustHost);
  const mustAdd = document.createElement("input");
  mustAdd.type = "text";
  mustAdd.placeholder = "Rule every step inherits";
  const mustBtn = document.createElement("button");
  mustBtn.type = "button";
  mustBtn.className = "quiet";
  mustBtn.textContent = "Add rule";
  mustBtn.addEventListener("click", () => {
    const text = mustAdd.value.trim();
    if (!text) return;
    pushHistory();
    loop.must.push(text);
    mustAdd.value = "";
    renderMust(loop.must, mustHost);
    persistSoon();
  });
  const mustLabel = document.createElement("p");
  mustLabel.className = "section-label";
  mustLabel.textContent = "Rules on the whole loop";
  root.append(mustLabel, mustHost, field("New rule", mustAdd), mustBtn);

  for (const [key, label] of capFields(loop)) {
    const input = document.createElement("input");
    input.type = "number";
    input.className = "num";
    input.min = "0";
    input.value = loop.caps[key];
    armOnce(input);
    input.addEventListener("input", () => {
      loop.caps[key] = num(input.value);
      derived();
      persistSoon();
      renderSwitcher();
    });
    root.appendChild(field(label, input));
  }

  const quoteLabel = document.createElement("p");
  quoteLabel.className = "section-label";
  quoteLabel.textContent = "Shipped next_loop, one sentence";
  const quote = document.createElement("p");
  quote.className = "quote";
  quote.textContent = TODAY[loop.lane] || "A custom loop has no shipped one-liner.";
  const note = document.createElement("p");
  note.className = "lede";
  note.textContent = "That sentence is what an agent gets today. The recipe is the instruction instead. The agent executes it. This page does not.";
  const actions = document.createElement("div");
  actions.className = "actions";
  const walk = document.createElement("button");
  walk.type = "button";
  walk.textContent = "Read the recipe";
  walk.addEventListener("click", () => {
    state.tab = "run";
    showTab();
    renderRecipe();
  });
  const fork = document.createElement("button");
  fork.type = "button";
  fork.className = "quiet";
  fork.textContent = "Fork";
  fork.addEventListener("click", forkLoop);
  actions.append(walk, fork);
  if (loop.shipped) {
    const reset = document.createElement("button");
    reset.type = "button";
    reset.className = "quiet";
    reset.textContent = "Reset to shipped";
    reset.addEventListener("click", () => armButton(reset, "Confirm reset", resetLoop));
    actions.appendChild(reset);
  } else {
    const del = document.createElement("button");
    del.type = "button";
    del.className = "danger";
    del.textContent = "Delete loop";
    del.addEventListener("click", () => armButton(del, "Confirm delete", deleteLoop));
    actions.appendChild(del);
  }
  root.append(quoteLabel, quote, note, actions);
}

function capFields(loop) {
  if (loop.lane === "find") return [["max_shortlist_per_cycle", "Shortlist cap"]];
  if (loop.lane === "apply") return [["max_applies_per_day", "Applies per day"]];
  if (loop.lane === "outreach") return [["max_outreach_touches_per_person", "Touches per person"]];
  return Object.keys(loop.caps || {}).map((key) => [key, key]);
}

function armButton(button, label, fn) {
  if (button.dataset.armed === "1") {
    fn();
    return;
  }
  const previous = button.textContent;
  button.dataset.armed = "1";
  button.textContent = label;
  setTimeout(() => {
    button.dataset.armed = "0";
    button.textContent = previous;
  }, 2500);
}

function resetLoop() {
  const loop = active();
  if (!loop.shipped) return;
  pushHistory();
  const fresh = shippedLoops().find((item) => item.id === loop.id);
  const index = state.loops.findIndex((item) => item.id === loop.id);
  state.loops[index] = fresh;
  state.selected = null;
  state.walk = null;
  paint({ scenario: true });
}

function deleteLoop() {
  const loop = active();
  if (loop.shipped) return;
  pushHistory();
  state.loops = state.loops.filter((item) => item.id !== loop.id);
  state.activeId = state.loops[0].id;
  state.selected = null;
  state.walk = null;
  paint({ scenario: true });
}

function forkLoop() {
  pushHistory();
  const copy = structuredClone(active());
  copy.id = "fork-" + uid();
  copy.shipped = false;
  copy.name = active().name + " fork";
  state.loops.push(copy);
  state.activeId = copy.id;
  state.selected = null;
  state.walk = null;
  state.cam = { x: 28, y: 96, k: 1 };
  paint({ scenario: true });
}

function renderScenario() {
  const root = q("scenario");
  if (!root) return;
  const loop = active();
  root.replaceChildren();
  const fields = SCENARIO_FIELDS.filter((item) => item.lanes.includes(loop.lane));
  for (const item of fields) {
    root.appendChild(scenarioControl(item));
  }
  const custom = loop.nodes.filter((step) => step.kind === "if" && step.custom);
  if (custom.length) {
    const label = document.createElement("p");
    label.className = "section-label";
    label.textContent = "Ifs you added";
    root.appendChild(label);
    for (const step of custom) {
      if (state.scenario[step.conditionKey] === undefined) state.scenario[step.conditionKey] = true;
      root.appendChild(scenarioControl({ key: step.conditionKey, label: step.title, type: "bool" }));
    }
  }
  derived();
}

function scenarioControl(item) {
  if (item.type === "num") {
    const input = document.createElement("input");
    input.type = "number";
    input.className = "num";
    input.min = "0";
    input.value = state.scenario[item.key];
    input.addEventListener("input", () => {
      state.scenario[item.key] = num(input.value);
      derived();
      persistSoon();
    });
    return field(item.label, input);
  }
  const input = document.createElement("input");
  input.type = "checkbox";
  input.checked = !!state.scenario[item.key];
  input.addEventListener("change", () => {
    state.scenario[item.key] = input.checked;
    derived();
    persistSoon();
  });
  const row = document.createElement("label");
  row.className = "check";
  row.append(input, document.createTextNode(item.label));
  return row;
}

function derived() {
  const loop = active();
  const s = state.scenario;
  const el = q("derived");
  if (!el) return;
  if (loop.lane === "find") {
    el.textContent = "Can run: " + (flag(loop, s, "canFind") ? "yes" : "no") + ". Stop after this pass: " + (flag(loop, s, "stopFind") ? "yes" : "no") + ".";
  } else if (loop.lane === "apply") {
    el.textContent = "Can run: " + (flag(loop, s, "canApply") ? "yes" : "no") + ". Another apply is allowed after this one: " + (flag(loop, s, "underCap") ? "yes" : "no") + ".";
  } else if (loop.lane === "outreach") {
    el.textContent = "Can run: " + (flag(loop, s, "canOutreach") ? "yes" : "no") + ". Another touch is allowed: " + (flag(loop, s, "moreTouches") ? "yes" : "no") + ".";
  } else {
    el.textContent = "Custom loop. Switches apply when the walk reaches an If you added.";
  }
}

function showTab() {
  q("pane-step").classList.toggle("on", state.tab === "step");
  q("pane-run").classList.toggle("on", state.tab === "run");
  for (const btn of root.querySelectorAll(".tabs button")) btn.classList.toggle("on", btn.dataset.tab === state.tab);
}

function statusClass(status) {
  if (status === "blocked") return "status bad";
  if (status === "done") return "status good";
  return "status";
}

function compileRecipe(loop) {
  const nodes = loop.nodes.filter((n) => n.kind !== "start").slice().sort((a, b) => (a.x - b.x) || (a.y - b.y));
  const number = new Map(nodes.map((n, i) => [n.id, i + 1]));
  function dest(edge, fromNum) {
    if (!edge) return "missing wire. The recipe is unfinished.";
    const target = loop.nodes.find((n) => n.id === edge.to);
    if (!target) return "missing step";
    if (target.kind === "start") return "the start";
    const num = number.get(target.id);
    const again = num && num < fromNum ? " (again)" : "";
    return "step " + num + " · " + target.title + again;
  }
  const introLines = [
    loop.name + "  ·  " + (loop.lane || "custom"),
    "Goal: " + (loop.goal || ""),
    "",
    "This is a recipe. You execute it. You decide every If. You call the tools. You load the skills. The website does not run these steps.",
  ];
  if (loop.must && loop.must.length) {
    introLines.push("", "Rules:");
    loop.must.forEach((rule) => introLines.push("- " + rule));
  }
  const caps = Object.entries(loop.caps || {});
  if (caps.length) {
    introLines.push("", "Caps:");
    caps.forEach(([key, value]) => introLines.push("- " + key + ": " + value));
  }
  const unfinished = validate(loop).filter((problem) => /wire|Wire|missing/i.test(problem));
  if (unfinished.length) {
    introLines.push("", "Unfinished:");
    unfinished.forEach((problem) => introLines.push("- " + problem));
  }
  const start = loop.nodes.find((n) => n.kind === "start");
  const startOut = start && loop.edges.find((e) => e.from === start.id && e.port === "out");
  if (startOut) introLines.push("", "Begin at " + dest(startOut, 0) + ".");
  const steps = nodes.map((step) => {
    const n = number.get(step.id);
    const lines = [n + ". " + step.title + "  [" + kindLabel(step.kind) + (step.optional ? ", optional" : "") + (step.disabled ? ", off" : "") + "]"];
    if (step.disabled) lines.push("Skip this step.");
    else {
      if (step.override && step.override.trim()) lines.push("Override (this wins): " + step.override.trim());
      if (step.kind === "skill" && step.skill) lines.push("Load skill " + step.skill.slug + " (tag " + step.skill.tag + ") with read_skill. Then record_use.");
      if (step.kind === "ui" && step.ui) lines.push("Call " + step.ui.tool + (step.ui.args ? " (" + step.ui.args + ")" : "") + ".");
      if (step.instruction && step.instruction.trim()) lines.push(step.instruction.trim());
      if (step.must && step.must.length) lines.push("Must: " + step.must.join(" "));
    }
    if (step.kind === "if") {
      const yes = loop.edges.find((e) => e.from === step.id && e.port === "yes");
      const no = loop.edges.find((e) => e.from === step.id && e.port === "no");
      if (step.disabled) lines.push("Continue → " + dest(yes, n));
      else {
        lines.push("You decide. The website does not.");
        lines.push("YES when: " + (step.condition || step.title));
        lines.push("YES → " + dest(yes, n));
        lines.push("NO → " + dest(no, n));
      }
    } else if (step.kind === "end") {
      lines.push("Stop this lane (" + (step.outcome === "blocked" ? "blocked" : "done") + ").");
    } else {
      const edge = loop.edges.find((e) => e.from === step.id && e.port === "out");
      lines.push("Then → " + dest(edge, n));
    }
    return { id: step.id, text: lines.join("\n") };
  });
  const intro = introLines.join("\n");
  return { intro, steps, full: intro + "\n\n" + steps.map((step) => step.text).join("\n\n") };
}

function renderRecipe() {
  const root = q("trace");
  if (!root) return;
  const compiled = compileRecipe(active());
  const stick = root.scrollTop;
  root.replaceChildren();
  const intro = document.createElement("pre");
  intro.id = "recipe-intro";
  intro.textContent = compiled.intro;
  root.appendChild(intro);
  const selected = state.selected && state.selected.type === "node" ? state.selected.id : "";
  for (const step of compiled.steps) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "recipe-step" + (step.id === selected ? " on" : "");
    btn.textContent = step.text;
    btn.addEventListener("click", () => {
      const node = byId(step.id);
      if (!node) return;
      state.selected = { type: "node", id: node.id };
      renderInspector();
      syncNodes();
      panTo(node);
      renderRecipe();
    });
    root.appendChild(btn);
  }
  root.scrollTop = stick;
}

function copyRecipe() {
  const text = compileRecipe(active()).full;
  const done = () => {
    const btn = q("copy-recipe");
    if (!btn) return;
    const previous = btn.textContent;
    btn.textContent = "Copied";
    setTimeout(() => { btn.textContent = previous; }, 1200);
  };
  const fallback = () => {
    const area = document.createElement("textarea");
    area.value = text;
    document.body.appendChild(area);
    area.select();
    document.execCommand("copy");
    area.remove();
    done();
  };
  if (navigator.clipboard && navigator.clipboard.writeText) navigator.clipboard.writeText(text).then(done).catch(fallback);
  else fallback();
}

function renderTrace() {
  renderRecipe();
}

function syncWalkButtons() {
  const next = q("walk-next");
  const end = q("walk-end");
  if (!next || !end) return;
  const walking = !!(state.walk && !state.walk.done);
  next.disabled = !walking;
  end.disabled = !!(state.walk && state.walk.done);
}

function afterWalk() {
  syncNodes();
  drawEdges();
  renderTrace();
  syncWalkButtons();
  const last = state.walk && state.walk.trace[state.walk.trace.length - 1];
  if (!last) return;
  const step = byId(last.step_id);
  if (step) panTo(step);
}

function startWalk() {
  state.walk = freshWalk(active());
  take(active(), state.scenario, state.walk);
  afterWalk();
}

function nextStep() {
  if (!state.walk || state.walk.done) return;
  take(active(), state.scenario, state.walk);
  afterWalk();
}

function runToEnd() {
  if (!state.walk) state.walk = freshWalk(active());
  let guard = 0;
  while (state.walk && !state.walk.done && guard < 40) {
    take(active(), state.scenario, state.walk);
    guard += 1;
  }
  afterWalk();
}

function panTo(step) {
  const rect = viewport.getBoundingClientRect();
  const k = state.cam.k < 0.75 ? 1 : state.cam.k;
  state.cam.k = k;
  state.cam.x = rect.width * 0.42 - (step.x + NODE_W / 2) * k;
  state.cam.y = rect.height * 0.38 - (step.y + NODE_H / 2) * k;
  applyCam();
}

function fit() {
  const nodes = active().nodes;
  if (!nodes.length) return;
  const minX = Math.min(...nodes.map((n) => n.x)) - 36;
  const minY = Math.min(...nodes.map((n) => n.y)) - 28;
  const maxX = Math.max(...nodes.map((n) => n.x + NODE_W)) + 64;
  const maxY = Math.max(...nodes.map((n) => n.y + NODE_H)) + 110;
  const rect = viewport.getBoundingClientRect();
  const k = Math.min(rect.width / (maxX - minX), rect.height / (maxY - minY));
  state.cam.k = Math.max(0.28, Math.min(k, 1));
  state.cam.x = (rect.width - (maxX - minX) * state.cam.k) / 2 - minX * state.cam.k;
  state.cam.y = (rect.height - (maxY - minY) * state.cam.k) / 2 - minY * state.cam.k;
  applyCam();
}

function connect(from, port, to) {
  const source = byId(from);
  const target = byId(to);
  if (!source || !target || source.kind === "end" || target.kind === "start") return false;
  if (source.kind === "if" && port !== "yes" && port !== "no") return false;
  if (source.kind !== "if" && port !== "out") return false;
  pushHistory();
  const loop = active();
  loop.edges = loop.edges.filter((e) => !(e.from === from && e.port === port));
  loop.edges.push({ id: uid(), from, to, port });
  state.walk = null;
  paint();
  return true;
}

function deleteSelection() {
  const selected = state.selected;
  if (!selected) return;
  const loop = active();
  if (selected.type === "edge") {
    if (!loop.edges.some((e) => e.id === selected.id)) return;
    pushHistory();
    loop.edges = loop.edges.filter((e) => e.id !== selected.id);
  } else {
    const step = byId(selected.id);
    if (!step || step.kind === "start") return;
    pushHistory();
    removeNode(loop, selected.id);
  }
  state.selected = null;
  state.walk = null;
  paint({ scenario: true });
}

function exportLoop() {
  const loop = active();
  const payload = Object.assign({}, loop, { instruction: compileRecipe(loop).full });
  const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json" });
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = (active().lane || "loop") + ".loop.json";
  a.click();
  URL.revokeObjectURL(a.href);
}

function importProblem(data) {
  if (!data || typeof data !== "object") return "Need a loop object.";
  if (!Array.isArray(data.nodes) || !Array.isArray(data.edges)) return "Need nodes and edges arrays.";
  if (data.nodes.some((n) => !n || !n.id || !n.kind)) return "A node is missing an id or kind.";
  if (data.edges.some((e) => !e || !e.from || !e.to || !e.port)) return "A wire is missing from, to, or port.";
  return "";
}

function showImportError(msg) {
  const goal = q("goal");
  if (!goal) return;
  goal.textContent = msg;
  goal.style.color = "var(--bad)";
}

function importLoop(file) {
  const reader = new FileReader();
  reader.onload = () => {
    try {
      const data = JSON.parse(String(reader.result));
      const problem = importProblem(data);
      if (problem) {
        showImportError(problem);
        return;
      }
      pushHistory();
      data.id = "import-" + uid();
      data.shipped = false;
      data.name = (data.name || "Imported") + " import";
      data.must = data.must || [];
      data.caps = data.caps || {};
      data.nodes = data.nodes.map((n) => Object.assign(node({ id: n.id, kind: n.kind, col: 0, row: 0, title: n.title || n.id }), n));
      state.loops.push(data);
      state.activeId = data.id;
      state.selected = null;
      state.walk = null;
      paint({ scenario: true });
    } catch (err) {
      showImportError("That file is not JSON.");
    }
  };
  reader.readAsText(file);
}

function paint(opts) {
  const options = opts || {};
  renderSwitcher();
  renderGoal();
  showTab();
  syncNodes();
  drawEdges();
  if (options.inspector !== false) renderInspector();
  if (options.scenario) renderScenario();
  renderRecipe();
  renderStepList();
  updateSelectionBar();
  setSurface(state.surface || "canvas");
  applyCam();
  persistSoon();
}

function selectNode(id, pan) {
  const step = byId(id);
  if (!step) return;
  state.selected = { type: "node", id };
  state.tab = "step";
  showTab();
  renderInspector();
  syncNodes();
  drawEdges();
  renderStepList();
  updateSelectionBar();
  if (pan) ensureVisible(step);
  if (narrow() && state.surface === "add") setSurface("edit");
}

function narrow() {
  return window.matchMedia("(max-width: 899px)").matches;
}

function setSurface(name) {
  state.surface = name === "add" || name === "edit" ? name : "canvas";
  q("app").dataset.surface = state.surface;
  for (const btn of root.querySelectorAll("#mobile-nav button")) {
    btn.classList.toggle("on", btn.dataset.surface === state.surface);
  }
  if (state.surface === "canvas") {
    requestAnimationFrame(() => {
      applyCam();
      if (state.selected && state.selected.type === "node") {
        const step = byId(state.selected.id);
        if (step) ensureVisible(step);
      }
    });
  }
}

function renderStepList() {
  const root = q("step-list");
  if (!root) return;
  const selected = state.selected && state.selected.type === "node" ? state.selected.id : "";
  const stick = root.scrollTop;
  const nodes = active().nodes.slice().sort((a, b) => (a.x - b.x) || (a.y - b.y));
  root.replaceChildren();
  for (const step of nodes) {
    const row = document.createElement("div");
    row.className = "step-row" + (step.id === selected ? " on" : "");
    const open = document.createElement("button");
    open.type = "button";
    open.className = "quiet";
    open.textContent = kindLabel(step.kind) + "  " + step.title;
    open.addEventListener("click", () => selectNode(step.id, true));
    row.appendChild(open);
    if (step.kind !== "start") {
      const del = document.createElement("button");
      del.type = "button";
      del.className = "quiet";
      del.textContent = "Delete";
      del.addEventListener("click", (e) => {
        e.stopPropagation();
        state.selected = { type: "node", id: step.id };
        deleteSelection();
      });
      row.appendChild(del);
    }
    root.appendChild(row);
  }
  root.scrollTop = stick;
}

function updateSelectionBar() {
  const bar = q("selection-bar");
  if (!bar) return;
  const selected = state.selected;
  if (!selected) {
    bar.hidden = true;
    return;
  }
  const name = q("selection-name");
  const del = q("selection-delete");
  if (selected.type === "edge") {
    bar.hidden = false;
    name.textContent = "Wire";
    del.disabled = false;
    return;
  }
  const step = byId(selected.id);
  if (!step) {
    bar.hidden = true;
    return;
  }
  bar.hidden = false;
  name.textContent = kindLabel(step.kind) + " · " + step.title;
  del.disabled = step.kind === "start";
}

function ensureVisible(step) {
  if (!step) return;
  const rect = viewport.getBoundingClientRect();
  const x = state.cam.x + step.x * state.cam.k;
  const y = state.cam.y + step.y * state.cam.k;
  const right = x + NODE_W * state.cam.k;
  const bottom = y + NODE_H * state.cam.k;
  if (x < 16 || y < 56 || right > rect.width - 16 || bottom > rect.height - 16) panTo(step);
}

let dragGhost = null;
function showGhost(label, x, y) {
  if (!dragGhost) {
    dragGhost = document.createElement("div");
    dragGhost.id = "drag-ghost";
    document.body.appendChild(dragGhost);
  }
  dragGhost.textContent = label;
  dragGhost.style.left = (x + 14) + "px";
  dragGhost.style.top = (y + 14) + "px";
}

function hideGhost() {
  if (dragGhost) dragGhost.remove();
  dragGhost = null;
  viewport.classList.remove("drop-target");
}

function dragLabel(data) {
  return data.title || data.slug || data.tool || "Step";
}

function bindPaletteDrag(el, data) {
  el.addEventListener("pointerdown", (e) => {
    if (e.button !== 0 || e.target.closest("button")) return;
    e.preventDefault();
    const start = { x: e.clientX, y: e.clientY, pointer: e.pointerId, moved: false };
    function move(ev) {
      if (ev.pointerId !== start.pointer) return;
      if (Math.abs(ev.clientX - start.x) + Math.abs(ev.clientY - start.y) < 6) return;
      start.moved = true;
      showGhost(dragLabel(data), ev.clientX, ev.clientY);
      const rect = viewport.getBoundingClientRect();
      const inside = ev.clientX >= rect.left && ev.clientX <= rect.right && ev.clientY >= rect.top && ev.clientY <= rect.bottom;
      viewport.classList.toggle("drop-target", inside);
    }
    function up(ev) {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      const moved = start.moved;
      hideGhost();
      if (ev.pointerId !== start.pointer) return;
      if (!moved) {
        paletteNode(data);
        return;
      }
      const rect = viewport.getBoundingClientRect();
      const inside = ev.clientX >= rect.left && ev.clientX <= rect.right && ev.clientY >= rect.top && ev.clientY <= rect.bottom;
      if (inside) paletteNode(data, clientToWorld(ev.clientX, ev.clientY));
      else paletteNode(data, viewCenter());
    }
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  });
}

function renderPalette() {
  const kinds = q("add-kind");
  const specs = [
    { type: "task", label: "Task", hint: "do this" },
    { type: "if", label: "If / else", hint: "yes or no" },
    { type: "skill", label: "Skill load", hint: "read_skill" },
    { type: "ui", label: "UI call", hint: "tool" },
    { type: "end", label: "End", hint: "done or blocked" },
  ];
  for (const spec of specs) {
    if (spec.type === "skill") continue;
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "row-btn";
    btn.innerHTML = "<span>" + spec.label + "</span><small>" + spec.hint + "</small>";
    btn.addEventListener("click", () => paletteNode(spec.type === "ui" ? { type: "ui", tool: "read_steers", args: "" } : { type: spec.type }));
    kinds.appendChild(btn);
  }
  const tasks = q("task-list");
  for (const task of TASKS) {
    tasks.appendChild(paletteRow({ type: "task", title: task.title, instruction: task.instruction }, task.title, "task"));
  }
  const filter = q("skill-filter");
  const list = q("skill-list");
  function drawSkills() {
    const q = filter.value.trim().toLowerCase();
    list.replaceChildren();
    for (const skill of SKILLS) {
      if (q && !skill.slug.includes(q) && !skill.tag.includes(q) && !skill.blurb.toLowerCase().includes(q)) continue;
      list.appendChild(paletteRow({ type: "skill", slug: skill.slug, tag: skill.tag, blurb: skill.blurb }, skill.slug, skill.tag));
    }
  }
  filter.addEventListener("input", drawSkills);
  drawSkills();
  const calls = q("call-list");
  for (const call of CALLS) {
    calls.appendChild(paletteRow({ type: "ui", tool: call.tool, args: call.args }, call.tool, call.args || "call"));
  }
}

function paletteRow(data, title, hint) {
  const row = document.createElement("div");
  row.className = "pal-row";
  const text = document.createElement("span");
  text.textContent = title;
  const small = document.createElement("small");
  small.textContent = hint;
  const btn = document.createElement("button");
  btn.type = "button";
  btn.textContent = "Add";
  btn.setAttribute("aria-label", "Add " + title);
  btn.addEventListener("click", (e) => {
    e.stopPropagation();
    paletteNode(data);
  });
  row.append(text, small, btn);
  bindPaletteDrag(row, data);
  return row;
}

function zoomBy(factor) {
  const rect = viewport.getBoundingClientRect();
  const before = clientToWorld(rect.left + rect.width / 2, rect.top + rect.height / 2);
  state.cam.k = Math.min(1.6, Math.max(0.28, state.cam.k * factor));
  state.cam.x = rect.width / 2 - before.x * state.cam.k;
  state.cam.y = rect.height / 2 - before.y * state.cam.k;
  applyCam();
}

viewport.addEventListener("pointerdown", (e) => {
  if (e.button !== 0) return;
  if (e.target.closest(".zoom, .hud, #selection-bar, .nudge")) return;
  const port = e.target.closest(".port");
  if (port && port.dataset.port !== "in") {
    e.preventDefault();
    const id = port.closest(".node").dataset.id;
    gesture = { type: "wire", from: id, port: port.dataset.port, pointer: e.pointerId };
    try { viewport.setPointerCapture(e.pointerId); } catch (err) { /* pointer already captured */ }
    return;
  }
  const nodeEl = e.target.closest(".node");
  if (nodeEl) {
    const id = nodeEl.dataset.id;
    const step = byId(id);
    if (!step) return;
    selectNode(id, false);
    gesture = { type: "node", id, pointer: e.pointerId, sx: e.clientX, sy: e.clientY, ox: step.x, oy: step.y, hist: false };
    try { viewport.setPointerCapture(e.pointerId); } catch (err) { /* pointer already captured */ }
    return;
  }
  if (e.target.dataset && e.target.dataset.edge) {
    state.selected = { type: "edge", id: e.target.dataset.edge };
    state.tab = "step";
    showTab();
    renderInspector();
    drawEdges();
    updateSelectionBar();
    return;
  }
  gesture = { type: "pan", pointer: e.pointerId, sx: e.clientX, sy: e.clientY, ox: state.cam.x, oy: state.cam.y, moved: false };
  viewport.classList.add("panning");
  try { viewport.setPointerCapture(e.pointerId); } catch (err) { /* pointer already captured */ }
});

viewport.addEventListener("pointermove", (e) => {
  if (!gesture || e.pointerId !== gesture.pointer) return;
  if (gesture.type === "pan") {
    if (Math.abs(e.clientX - gesture.sx) + Math.abs(e.clientY - gesture.sy) > 3) gesture.moved = true;
    state.cam.x = gesture.ox + (e.clientX - gesture.sx);
    state.cam.y = gesture.oy + (e.clientY - gesture.sy);
    applyCam();
  } else if (gesture.type === "node") {
    const dist = Math.abs(e.clientX - gesture.sx) + Math.abs(e.clientY - gesture.sy);
    if (dist < 4) return;
    if (!gesture.hist) {
      gesture.hist = true;
      pushHistory();
    }
    const p0 = clientToWorld(gesture.sx, gesture.sy);
    const p1 = clientToWorld(e.clientX, e.clientY);
    const step = byId(gesture.id);
    if (!step) return;
    step.x = snap(gesture.ox + p1.x - p0.x);
    step.y = snap(gesture.oy + p1.y - p0.y);
    const el = root.querySelector('.node[data-id="' + CSS.escape(step.id) + '"]');
    if (el) {
      el.classList.add("dragging");
      el.style.left = step.x + "px";
      el.style.top = step.y + "px";
    }
    drawEdges();
  } else if (gesture.type === "wire") {
    const step = byId(gesture.from);
    state.wire = { fromXY: portXY(step, gesture.port), toXY: clientToWorld(e.clientX, e.clientY) };
    drawEdges();
  }
});

viewport.addEventListener("pointerup", (e) => {
  if (!gesture || e.pointerId !== gesture.pointer) return;
  const current = gesture;
  gesture = null;
  viewport.classList.remove("panning");
  if (current.type === "wire") {
    state.wire = null;
    const el = document.elementFromPoint(e.clientX, e.clientY);
    const host = el && el.closest(".node");
    const to = host ? host.dataset.id : "";
    if (!(to && to !== current.from && connect(current.from, current.port, to))) drawEdges();
    return;
  }
  if (current.type === "node") {
    const el = root.querySelector('.node[data-id="' + CSS.escape(current.id) + '"]');
    if (el) el.classList.remove("dragging");
    if (current.hist) {
      state.walk = null;
      renderTrace();
      renderStepList();
      updateSelectionBar();
      renderSwitcher();
      persistSoon();
    }
    return;
  }
  if (!current.moved) {
    state.selected = null;
    renderInspector();
    syncNodes();
    renderStepList();
    updateSelectionBar();
  }
});

viewport.addEventListener("wheel", (e) => {
  e.preventDefault();
  if (e.ctrlKey || e.metaKey) {
    const before = clientToWorld(e.clientX, e.clientY);
    const factor = e.deltaY < 0 ? 1.08 : 0.92;
    state.cam.k = Math.min(1.6, Math.max(0.28, state.cam.k * factor));
    const rect = viewport.getBoundingClientRect();
    state.cam.x = e.clientX - rect.left - before.x * state.cam.k;
    state.cam.y = e.clientY - rect.top - before.y * state.cam.k;
  } else if (Math.abs(e.deltaX) > Math.abs(e.deltaY)) {
    state.cam.x -= e.deltaX;
    state.cam.y -= e.deltaY;
  } else if (e.shiftKey) {
    state.cam.y -= e.deltaY;
  } else {
    state.cam.x -= e.deltaY;
  }
  applyCam();
}, { passive: false });

viewport.addEventListener("dragover", (e) => {
  e.preventDefault();
});

viewport.addEventListener("drop", (e) => {
  e.preventDefault();
  let data = null;
  try {
    data = JSON.parse(e.dataTransfer.getData("application/x-jobos") || e.dataTransfer.getData("text/plain") || "null");
  } catch (err) {
    data = null;
  }
  if (!data || !data.type) return;
  const el = document.elementFromPoint(e.clientX, e.clientY);
  const host = el && el.closest(".node");
  if (host && data.type === "skill") {
    const step = byId(host.dataset.id);
    if (step && step.kind === "skill") {
      pushHistory();
      const previous = step.skill ? step.skill.slug : "";
      step.skill = { slug: data.slug, tag: data.tag };
      if (step.title === previous) step.title = data.slug;
      syncNodes();
      if (state.selected && state.selected.id === step.id) renderInspector();
      persistSoon();
      return;
    }
  }
  if (host && data.type === "ui") {
    const step = byId(host.dataset.id);
    if (step && step.kind === "ui") {
      pushHistory();
      step.ui = { tool: data.tool, args: data.args || "" };
      step.title = data.tool;
      syncNodes();
      if (state.selected && state.selected.id === step.id) renderInspector();
      persistSoon();
      return;
    }
  }
  paletteNode(data, clientToWorld(e.clientX, e.clientY));
});

const onKey = (e) => {
  const typing = e.target.closest("input, textarea, select");
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "z" && !typing) {
    e.preventDefault();
    if (e.shiftKey) return;
    undo();
    return;
  }
  if (typing) return;
  if (e.key === "Delete" || e.key === "Backspace") {
    e.preventDefault();
    deleteSelection();
  } else if (e.key === "ArrowRight") state.cam.x -= 56;
  else if (e.key === "ArrowLeft") state.cam.x += 56;
  else if (e.key === "ArrowDown") state.cam.y -= 56;
  else if (e.key === "ArrowUp") state.cam.y += 56;
  else return;
  applyCam();
};
window.addEventListener("keydown", onKey);

q("fit").addEventListener("click", fit);
q("undo").addEventListener("click", undo);
q("selection-undo").addEventListener("click", undo);
q("zin").addEventListener("click", () => zoomBy(1.12));
q("zout").addEventListener("click", () => zoomBy(0.88));
q("export").addEventListener("click", exportLoop);
q("import-btn").addEventListener("click", () => q("import").click());
q("import").addEventListener("change", (e) => {
  const file = e.target.files && e.target.files[0];
  if (file) importLoop(file);
  e.target.value = "";
});
q("copy-recipe").addEventListener("click", copyRecipe);
q("selection-edit").addEventListener("click", () => {
  if (!state.selected || state.selected.type !== "node") return;
  selectNode(state.selected.id, true);
  setSurface("edit");
  const field = root.querySelector("#pane-step textarea, #pane-step input");
  if (field) field.focus();
});
for (const btn of root.querySelectorAll("#mobile-nav button")) {
  btn.addEventListener("click", () => setSurface(btn.dataset.surface));
}
q("selection-delete").addEventListener("click", deleteSelection);
q("pan-left").addEventListener("click", () => {
  state.cam.x += 360;
  applyCam();
});
q("pan-right").addEventListener("click", () => {
  state.cam.x -= 360;
  applyCam();
});
for (const btn of root.querySelectorAll(".tabs button")) {
  btn.addEventListener("click", () => {
    state.tab = btn.dataset.tab;
    showTab();
  });
}

renderPalette();
paint({ scenario: true });

const problems = selfCheck();
if (problems.length) {
  const banner = document.createElement("div");
  banner.id = "health";
  banner.textContent = problems.join(" | ");
  root.prepend(banner);
}


  return () => {
    window.removeEventListener("keydown", onKey);
    root.replaceChildren();
  };
}
