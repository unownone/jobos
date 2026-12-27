import { useState } from "react";
import { Button, Card } from "@unownone/destiny";
import "./connection-guide.css";

const starter =
  "Get started with jobOS. Call identify with your controller name and track, then call get_started.";

export function ConnectionGuide({
  url,
  copyText,
}: {
  url: string;
  copyText: (value: string) => Promise<boolean>;
}) {
  const [copying, setCopying] = useState("");
  const [announcement, setAnnouncement] = useState("");
  const [client, setClient] = useState("chatgpt");
  const clients = [
    {
      id: "chatgpt",
      name: "ChatGPT",
      setup:
        "In ChatGPT on the web, open Settings → Apps. Enable Developer mode under Advanced settings, then create an app named jobOS. Enter the MCP server URL and select OAuth.",
    },
    {
      id: "claude",
      name: "Claude",
      setup:
        "In Claude, open Settings → Connectors and choose Add custom connector. Name it jobOS, paste the MCP server URL, and select Connect.",
    },
    {
      id: "claude-code",
      name: "Claude Code",
      setup:
        "Run the command in your terminal. Open Claude Code and use /mcp to authenticate jobOS.",
      snippet: `claude mcp add --transport http jobos ${JSON.stringify(url)}`,
    },
    {
      id: "codex",
      name: "Codex",
      setup:
        "Run both commands in your terminal. Restart an open Codex session after configuring the server.",
      snippet: `codex mcp add jobos --url ${JSON.stringify(url)}\ncodex mcp login jobos`,
    },
    {
      id: "cursor",
      name: "Cursor",
      setup:
        "Merge this entry into your global ~/.cursor/mcp.json or your project’s .cursor/mcp.json. Open Cursor’s MCP settings and connect jobos.",
      snippet: JSON.stringify({ mcpServers: { jobos: { url } } }, null, 2),
    },
  ];
  const selected = clients.find((item) => item.id === client) ?? clients[0];

  async function copy(label: string, value: string) {
    setCopying(label);
    setAnnouncement("");
    const copied = await copyText(value);
    setAnnouncement(
      copied
        ? `${label} copied.`
        : `Copy failed. Select and copy the ${label.toLowerCase()} manually.`,
    );
    setCopying("");
  }

  function copyButton(label: string, value: string) {
    return (
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={Boolean(copying)}
        onClick={() => void copy(label, value)}
      >
        {copying === label ? "Copying…" : `Copy ${label}`}
      </Button>
    );
  }

  return (
    <>
      <Card
        className="connection-guide"
        aria-labelledby="mcp-server-heading"
      >
        <h2 id="mcp-server-heading">MCP server URL</h2>
        <div className="connection-value">
          <code>{url}</code>
          {copyButton("URL", url)}
        </div>
        {url.startsWith("http:") ? (
          <p className="muted">
            ChatGPT and Claude’s remote connectors require a publicly reachable
            HTTPS URL.
          </p>
        ) : null}
      </Card>
      <Card
        className="connection-guide"
        aria-labelledby="mcp-client-heading"
      >
        <h2 id="mcp-client-heading">Set up your client</h2>
        <div
          className="connection-clients"
          role="group"
          aria-label="MCP clients"
        >
          {clients.map((item) => (
            <Button
              key={item.id}
              type="button"
              variant={item.id === client ? "secondary" : "outline"}
              size="sm"
              aria-pressed={item.id === client}
              onClick={() => setClient(item.id)}
            >
              {item.name}
            </Button>
          ))}
        </div>
        <h3>{selected.name}</h3>
        <p>{selected.setup}</p>
        {selected.snippet ? (
          <div className="connection-value">
            <pre>
              <code>{selected.snippet}</code>
            </pre>
            {copyButton("configuration", selected.snippet)}
          </div>
        ) : null}
        <p className="muted">
          When prompted, sign in to jobOS and approve access.
        </p>
        <p>
          <a href="https://ikr.one/skills/jobos/" target="_blank" rel="noreferrer">
            Explore jobOS skills and setup
          </a>{" "}
          for finding roles, preparing applications and following up.
        </p>
      </Card>
      <Card
        className="connection-guide"
        aria-labelledby="mcp-start-heading"
      >
        <h2 id="mcp-start-heading">Start a session</h2>
        <p>Send this message in your client once jobOS is connected.</p>
        <div className="connection-value">
          <code>{starter}</code>
          {copyButton("starter prompt", starter)}
        </div>
      </Card>
      <p className="connection-feedback muted small" role="status">
        {announcement}
      </p>
    </>
  );
}
