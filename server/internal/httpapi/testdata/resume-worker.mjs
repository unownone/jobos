// Run the sibling repository's real Worker against an isolated SQLite database.
// Only transport and the synthetic owner's login are supplied by the harness.
import { createInterface } from "node:readline";
import { pathToFileURL } from "node:url";
import { resolve } from "node:path";

const load = file => import(pathToFileURL(resolve("server", file)));
const { handle } = await load("worker.ts");
const { database } = await load("local-db.ts");
const env = {
  DB: database(),
  JOBOS_RESUME_TRANSFER_ORIGINS: "https://hub.example",
  JOBOS_RESUME_TRANSFER_SECRET: process.env.JOBOS_RESUME_TRANSFER_SECRET,
};
for await (const line of createInterface({ input: process.stdin })) {
  const { url, method, headers, body } = JSON.parse(line);
  const request = new Request(url, { method, headers, body: body || undefined });
  const response = await handle(request, env, true);
  console.log(JSON.stringify({
    status: response.status,
    type: response.headers.get("content-type"),
    body: await response.text(),
  }));
}
