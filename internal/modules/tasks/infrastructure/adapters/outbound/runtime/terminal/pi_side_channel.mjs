// iworkflow side channel for pi: appends one JSON line per lifecycle event to the file named by
// IWF_SIDE_CHANNEL, so the application can follow the agent while the user drives its terminal UI.
import { appendFileSync } from "node:fs";

const target = process.env.IWF_SIDE_CHANNEL;

function emit(event) {
  if (!target) return;
  try {
    appendFileSync(target, JSON.stringify(event) + "\n");
  } catch {
    // The channel is best effort: a failed write must never disturb the agent.
  }
}

export default function (pi) {
  let prompts = 0;
  const open = [];

  pi.on("agent_start", () => emit({ type: "agent_start" }));
  // agent_settled, not agent_end: pi may still retry, compact or continue after agent_end.
  pi.on("agent_settled", () => emit({ type: "agent_settled" }));
  pi.on("ui_prompt_start", (event) => {
    const id = `ui-${++prompts}`;
    open.push(id);
    emit({ type: "dialog_start", id, kind: String(event.kind ?? ""), title: String(event.title ?? "") });
  });
  pi.on("ui_prompt_end", () => {
    const id = open.shift();
    if (id) emit({ type: "dialog_end", id });
  });
}
