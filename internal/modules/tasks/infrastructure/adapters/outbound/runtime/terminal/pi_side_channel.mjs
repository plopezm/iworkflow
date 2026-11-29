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

  // Background work outlives the run: the jobs the agent started and the subagents it owns keep running after
  // agent_settled, so the task is still working. Both are published on pi's event bus by gentle-pi.
  let jobs = 0;
  let subagents = 0;
  let reported = 0;
  const reportActivity = () => {
    const active = jobs + subagents;
    if (active === reported) return;
    reported = active;
    emit({ type: "activity", active });
  };
  pi.events?.on("gentle-ai:jobs-sidebar", (event) => {
    const list = Array.isArray(event?.snapshot?.jobs) ? event.snapshot.jobs : [];
    jobs = list.filter((job) => job !== null && typeof job === "object" && (job.status === undefined || job.status === "running")).length;
    reportActivity();
  });
  pi.events?.on("herdr:busy", (event) => {
    subagents = event?.active ? 1 : 0;
    reportActivity();
  });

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
