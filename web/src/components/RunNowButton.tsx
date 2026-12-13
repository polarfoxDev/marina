import { useEffect, useState } from "react";
import { api } from "../api";

interface RunNowButtonProps {
  instanceId: string;
  nodeUrl?: string; // set for instances on a mesh peer
  running?: boolean; // a backup is already in progress
  label?: string;
  onTriggered?: () => void;
}

type State = "idle" | "sending" | "queued" | "error";

export function RunNowButton({
  instanceId,
  nodeUrl,
  running = false,
  label = "Run now",
  onTriggered,
}: RunNowButtonProps) {
  const [state, setState] = useState<State>("idle");
  const [message, setMessage] = useState<string | null>(null);

  // Return to idle a few seconds after a result is shown
  useEffect(() => {
    if (state !== "queued" && state !== "error") return;
    const timeout = setTimeout(() => {
      setState("idle");
      setMessage(null);
    }, 5000);
    return () => clearTimeout(timeout);
  }, [state]);

  async function handleClick() {
    setState("sending");
    setMessage(null);
    try {
      await api.triggerBackup(instanceId, nodeUrl);
      setState("queued");
      onTriggered?.();
    } catch (err) {
      setState("error");
      setMessage(err instanceof Error ? err.message : "Failed to start backup");
    }
  }

  const disabled = running || state === "sending" || state === "queued";
  let text = label;
  if (running) text = "Running…";
  else if (state === "sending") text = "Starting…";
  else if (state === "queued") text = "Backup queued";

  return (
    <div className="flex items-center gap-3">
      {state === "error" && message && (
        <span className="text-xs text-red-600" role="alert">
          {message.trim()}
        </span>
      )}
      <button
        type="button"
        onClick={handleClick}
        disabled={disabled}
        title={
          running
            ? "A backup for this instance is already running"
            : "Start a backup for this instance right now"
        }
        className="inline-flex items-center px-3 py-1.5 rounded-md text-sm font-medium text-white bg-blue-600 hover:bg-blue-700 disabled:bg-gray-300 disabled:text-gray-600 disabled:cursor-not-allowed transition-colors"
      >
        {text}
      </button>
    </div>
  );
}
