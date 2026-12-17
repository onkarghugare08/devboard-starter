// Streaming client for the AI assistant (POST /api/chat → NDJSON events).
// Each line is one of: {"delta":"…"} | {"done":true} | {"error":"…"}.

export async function getChatStatus() {
  const res = await fetch('/api/chat/status');
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return res.json();
}

export async function streamChat({ message, projectId, history, signal, onDelta }) {
  const res = await fetch('/api/chat', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ message, project_id: projectId || 0, history }),
    signal,
  });

  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try { msg = (await res.json()).error || msg; } catch { /* non-JSON error body */ }
    throw new Error(msg);
  }

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';

  const handle = (line) => {
    if (!line.trim()) return false;
    const ev = JSON.parse(line);
    if (ev.error) throw new Error(ev.error);
    if (ev.delta) onDelta(ev.delta);
    return !!ev.done;
  };

  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const lines = buffer.split('\n');
    buffer = lines.pop(); // keep the trailing partial line for the next chunk
    for (const line of lines) {
      if (handle(line)) return;
    }
  }
  if (handle(buffer)) return;
  throw new Error('the assistant stopped unexpectedly');
}
