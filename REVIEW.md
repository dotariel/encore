# Review contract

The org standards apply to every change here. This contract adds the gates that are encore's own; each one cites the
document that holds the rule. Read the spec of what you change first: `docs/specs/<topic>.md`, listed in `CLAUDE.md`.

| Gate | Applies when | Fails when | Severity |
|---|---|---|---|
| The list never waits | A change touches the player's keys, ticks or drawing | Moving through the list or drawing a frame waits on the server, or drawing the song list or the stage reads a file ([server.md](docs/specs/server.md#tui)) | MAJOR |
| Requests send only what the spec lists | A change adds or alters a request to an outside service | The request carries more than the service's spec lists ([similar.md](docs/specs/similar.md#where-the-songs-come-from), [song-metadata.md](docs/specs/song-metadata.md#the-enrich-pass), [lyrics.md](docs/specs/lyrics.md), [media-keys.md](docs/specs/media-keys.md)) | MAJOR |
| A failed lookup changes nothing | A change touches the similar-songs lookup | A failure queues, downloads or saves anything, or its message doesn't say what failed ([similar.md](docs/specs/similar.md#errors)) | MAJOR |
| Agents get the same behavior as the person | A change alters what a key or command does and an MCP tool does the same thing | The tool does, or tells the agent, something else ([mcp.md](docs/specs/mcp.md)) | MINOR |
