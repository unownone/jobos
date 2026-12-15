"""Check a metadata-only MCP tools/list response, without accessing an account."""
import json
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[1]
REQUIRED = {
    "get_capabilities": "", "list_runs": "", "start_run": "brief sources target operation_key",
    "get_run": "run_id job_id", "revise_run": "run_id brief operation_key",
    "claim_partition": "run_id source worker operation_key",
    "heartbeat_partition": "run_id source epoch operation_key",
    "checkpoint_run": "run_id source epoch records cursor failure done operation_key",
    "pause_run": "run_id operation_key", "resume_run": "run_id operation_key",
    "cancel_run": "run_id operation_key", "list_jobs": "board_id", "list_boards": "",
    "create_board": "name operation_key", "queue_claim": "kinds",
    "get_action_approval_link": "id action", "take_action_permit": "id action",
    "preview_board_assignment": "board_id job_ids classify run_id remove",
    "assign_jobs_to_boards": "board_id job_ids classify run_id remove preview operation_key",
}


def check(doc):
    catalog = {t["name"]: t["inputSchema"] for t in doc.get("result", doc)["tools"]}
    missing = set()

    def fields(name, schema, value):
        if isinstance(value, list):
            for item in value:
                fields(name + "[]", schema.get("items", {}), item)
        if isinstance(value, dict):
            props = schema.get("properties", {})
            for key, item in value.items():
                if key not in props:
                    missing.add(name + "." + key)
                else:
                    fields(name + "." + key, props[key], item)

    def tool(name, args):
        if name not in catalog:
            missing.add(name)
        else:
            fields(name, catalog[name], args)

    for name, required in REQUIRED.items():
        tool(name, dict.fromkeys(required.split()))
    for slug in ("job-discovery", "board-management"):
        text = (ROOT / "skills" / slug / "SKILL.md").read_text()
        for block in re.findall(r"```json\n(.*?)\n```", text, re.S):
            for example in json.loads(block):
                tool(example["tool"], example["args"])
    return sorted(missing)


if __name__ == "__main__":
    missing = check(json.loads(Path(sys.argv[1]).read_text()))
    if missing:
        sys.exit("Connector upgrade required. No tag fallback. Missing " + ", ".join(missing))
    print("Workflow tools and worked example fields present. Check get_capabilities for version 2.")
