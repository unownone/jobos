"""Run with a freshly built local Hub binary. No configurable remote target."""
import datetime as dt
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import time
from urllib.request import urlopen

from playwright.sync_api import sync_playwright, expect

ROOT = Path(__file__).resolve().parents[1]
with socket.socket() as sock:
    sock.bind(("127.0.0.1", 0))
    address = "127.0.0.1:%d" % sock.getsockname()[1]
url = "http://" + address
env = dict(PATH=os.environ["PATH"], HUB_ADDR=address, OPEN_SIGNUP="true", HUB_REPO_ROOT=str(ROOT),
           HUB_WEB_ROOT=str(ROOT / "web/dist"), HUB_PUBLIC_URL=url, OTEL_TRACES_EXPORTER="none")
server = subprocess.Popen([sys.argv[1]], env=env, cwd=ROOT)
try:
    for _ in range(100):
        try:
            urlopen(url+"/health", timeout=1).close()
            break
        except OSError:
            if server.poll() is not None:
                raise RuntimeError("Local Hub stopped")
            time.sleep(.1)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=shutil.which("chromium"), args=["--no-sandbox"])
        ctx = browser.new_context(base_url=url)
        ctx.route("**/*", lambda r: r.continue_() if r.request.url.startswith(url+"/") else r.abort())
        api = ctx.request
        auth = api.post("/api/auth/signup", data={"username":"fixture","password":"synthetic-password"})
        assert auth.ok, auth.text()
        headers = {"X-CSRF":auth.headers["x-csrf"]}
        profile = "name: Ada Lovelace\nemail: ada@lovelace.test\ntitles: [Engineer]\nlocations: [Bengaluru]\n"
        assert api.put("/api/candidate",headers={**headers,"Content-Type":"text/yaml"},data=profile).ok

        def post(op, **args):
            res = api.post("/api/workflow/"+op, headers=headers, data=args)
            assert res.ok, res.text()
            return res.json()

        run = post("start_run", operation_key="start",target=100,sources=["A"],
                   brief=dict(city="Bengaluru",country="IN",profile_version="1",days=14,allow_unpublished=True))
        owner = dict(run_id=run["run_id"],source="A")
        post("claim_partition",operation_key="work",worker="Piper",**owner)
        now = dt.datetime.now(dt.timezone.utc)
        rows = [dict(source="A",checked_at=now.isoformat(),employer="Fixture",title="Engineer",
                     req_id=str(i),original_date=now.date().isoformat(),date_quality="original",
                     mode="hybrid" if i%3 else "remote",eligible_countries=["IN"],city="Bengaluru",
                     large_public="yes" if i%3==1 else "no",apply_check="usable",
                     apply_url=f"https://jobs.invalid/{i}",requirements="Engineer",experience="verified",
                     availability="unknown" if 25<=i<35 or 169<=i<190 else "verified",
                     fit="no" if 35<=i<168 or i>=190 else "verified",pay_status="unpublished")
                for i in range(243)]
        post("checkpoint_run",operation_key="first",records=rows[:168],epoch=1,**owner)
        staged = post("checkpoint_run",operation_key="stage",records=rows[168:],stage="discovered",epoch=1,**owner)
        page = ctx.new_page()
        page.goto("/board")
        panel = page.get_by_role("region",name="Discovery and boards")
        expect(panel).to_contain_text("168 reviewed · 75 pending")
        expect(panel).to_contain_text("Piper working on A")
        post("checkpoint_run",operation_key="last",records=rows[168:],epoch=1,done=True,**owner)
        page.reload()
        expect(panel).to_contain_text("Review complete · 26/100 Apply Ready · target not met")
        expect(panel).to_contain_text("243 reviewed · 0 pending · 31 conditional · 186 skipped")
        expect(panel).to_contain_text("No active workers")
        page.get_by_text("Create board",exact=True).click()
        for name in ("Remote","Fortune","Normal"):
            page.get_by_label("Board name").fill(name)
            page.get_by_text("Save board",exact=True).click()
            expect(page.get_by_label("Board name")).to_have_value("")
        panel.get_by_text("Preview Remote",exact=False).click()
        expect(panel).to_contain_text("243 changes · 0 unchanged · 0 unresolved")
        panel.get_by_text("Confirm assignment").click()
        expect(panel).to_contain_text("243 memberships updated")
        page.reload()
        for name in ("Remote","Fortune","Normal"):
            with page.expect_response(lambda r: "/api/jobs?" in r.url and "board=" in r.url) as response:
                page.get_by_role("combobox",name="Board",exact=True).select_option(label=name)
            assert response.value.json()["matched"]==81
        job_id = staged["pending_ids"][0]
        events = api.get("/api/events", params={"job_id": job_id}).json()["events"]
        assert [e["action"] for e in events] == ["patch", "create"]
        assert events[0]["from_status"] == events[1]["to_status"] == "discovered"
        assert events[0]["to_status"] == api.get("/api/jobs/"+job_id).json()["job"]["status"]
        # A real SSE update must reload the currently selected native board.
        with page.expect_response(lambda r: "/api/jobs?" in r.url) as refreshed:
            assert api.patch("/api/jobs/"+job_id, headers=headers, data={"notes":"Synthetic refresh"}).ok
        assert "board=Normal" in refreshed.value.url
        assert refreshed.value.json()["matched"] == 81
        assert api.get("/api/jobs").json()["matched"]==243
        print("PASS 243 reviewed, 26/100, 31 conditional, 186 skipped, three boards of 81")
        assert api.get("/api/queue").json()["items"] == []
        # Separate memory-only workspace for explicit approval. No external worker.
        other = browser.new_context(base_url=url)
        other.route("**/*", lambda r: r.continue_() if r.request.url.startswith(url+"/") else r.abort())
        admin = other.request
        signup = admin.post("/api/auth/signup", data={"username":"approvaltest","password":"synthetic-password"})
        assert signup.ok, signup.text()
        csrf = {"X-CSRF": signup.headers["x-csrf"]}
        assert admin.put("/api/candidate", headers={**csrf,"Content-Type":"text/yaml"},data=profile).ok
        job = admin.post("/api/jobs", headers=csrf, data={
            "company":"Synthetic approval", "title":"Engineer", "status":"apply_ready",
            "apply_packet":{"url":"https://jobs.invalid/demo","steps":["submit"]}
        }).json()["job"]
        binding = [job["account_id"],job["id"],job["updated_at"],"submit"]
        revision = hashlib.sha256(json.dumps(binding,separators=(",",":")).encode()).hexdigest()
        review = other.new_page()
        review.goto("/board?approve=submit&job_id="+job["id"]+"&revision="+revision)
        button = review.get_by_role("button",name="Approve one application submission")
        expect(button).to_be_visible()
        assert admin.get("/api/queue").json()["items"] == []
        button.click()
        expect(review.get_by_text("Approval recorded.",exact=False)).to_be_visible()
        items = admin.get("/api/queue").json()["items"]
        assert len(items)==1 and items[0]["job_id"]==job["id"]
        print("PASS human approval required before enqueue in separate workspace")
        browser.close()
finally:
    server.terminate()
    server.wait(timeout=10)
