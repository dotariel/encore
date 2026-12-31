# Settings

Every option lives in one place the person can see and change: a modal in the player (`,`, the usual key for
preferences) and `encore config`. Single keys such as `N` and `c` are shortcuts to the same settings.

- A change is saved at once.
- Environment variables win over the file, and such a row is not edited.
- `settings.json` may hold an API key, so it is always written mode `0600` and the key is masked on screen.
- The server re-reads the file when it uses a setting instead of caching it, so a change reaches it without a
  restart or a protocol message.
- The library folder, socket and log path are environment-only: changing them means a different library or
  server, not a preference.
- Agents have no tool for settings ([why](mcp.md#choices)).
