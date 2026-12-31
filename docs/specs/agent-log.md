# Agent log

Your agents are your DJ, so you can see who has been at the decks and what they did.

- Events are appended to `agents.jsonl`, private (mode `0600`) and capped.
- The agent's environment also holds its tokens, so only named variables are ever read from it.
- Sessions are tagged so two from the same client can be told apart.
- A session counts as live only while its process runs, so a killed one doesn't stay live.
- The player announces only calls that changed something, and starts reading at the end of the log so opening
  it never replays history.
