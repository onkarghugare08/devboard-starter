/**
 * AI assistant tests:
 *   - the launcher opens a panel scoped to the current route (project vs all)
 *   - a streamed NDJSON answer renders incrementally, even when JSON lines are
 *     split across network chunks, and the request carries the project id
 *   - backend errors (503 offline) surface as an inline alert
 *   - streamChat rejects on a mid-stream {"error"} event
 */
import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Routes, Route } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ChatPanel } from './ChatPanel';
import { streamChat } from '../../api/chat';

const json = (body, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

function ndjsonStream(chunks) {
  const enc = new TextEncoder();
  return new Response(
    new ReadableStream({
      start(ctrl) {
        chunks.forEach((c) => ctrl.enqueue(enc.encode(c)));
        ctrl.close();
      },
    }),
    { headers: { 'Content-Type': 'application/x-ndjson' } },
  );
}

function mockFetch(chatResponse) {
  const calls = [];
  vi.stubGlobal('fetch', vi.fn(async (url, opts = {}) => {
    calls.push({ url, opts });
    if (url === '/api/projects') return json({ projects: [{ id: 1, name: 'Alpha' }] });
    if (url === '/api/chat/status') return json({ available: true, model_ready: true, model: 'qwen2.5:1.5b' });
    if (url === '/api/chat') return chatResponse();
    throw new Error(`unexpected fetch ${url}`);
  }));
  return calls;
}

function setup(path = '/') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="*" element={<ChatPanel />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => vi.unstubAllGlobals());

describe('ChatPanel', () => {
  it('opens scoped to all projects on the dashboard', async () => {
    mockFetch(() => json({}));
    const user = userEvent.setup();
    setup('/');

    await user.click(screen.getByRole('button', { name: /open ai assistant/i }));
    expect(screen.getByRole('dialog', { name: /ai assistant/i })).toBeInTheDocument();
    expect(screen.getByText('About all projects')).toBeInTheDocument();
    expect(await screen.findByLabelText(/online/i)).toBeInTheDocument();
  });

  it('streams an answer about the current project', async () => {
    // Split a JSON line across chunks to exercise the line buffer.
    const calls = mockFetch(() => ndjsonStream([
      '{"delta":"Task "}\n{"del',
      'ta":"#7 is overdue."}\n',
      '{"done":true}\n',
    ]));
    const user = userEvent.setup();
    setup('/projects/1');

    await user.click(screen.getByRole('button', { name: /open ai assistant/i }));
    expect(await screen.findByText('About Alpha')).toBeInTheDocument();

    await user.type(screen.getByLabelText('Message'), 'what is late?{Enter}');

    expect(await screen.findByText('Task #7 is overdue.')).toBeInTheDocument();
    expect(screen.getByText('what is late?')).toBeInTheDocument();

    const chatCall = calls.find((c) => c.url === '/api/chat');
    expect(JSON.parse(chatCall.opts.body)).toMatchObject({ message: 'what is late?', project_id: 1, history: [] });
    await waitFor(() => expect(screen.getByRole('button', { name: 'Send' })).toBeInTheDocument());
  });

  it('shows the backend error when the assistant is offline', async () => {
    mockFetch(() => json({ error: 'the AI assistant is unavailable right now' }, 503));
    const user = userEvent.setup();
    setup('/');

    await user.click(screen.getByRole('button', { name: /open ai assistant/i }));
    await user.type(screen.getByLabelText('Message'), 'hello{Enter}');

    expect(await screen.findByRole('alert')).toHaveTextContent('unavailable right now');
  });
});

describe('streamChat', () => {
  it('rejects on a mid-stream error event, after delivering earlier deltas', async () => {
    vi.stubGlobal('fetch', vi.fn(async () =>
      ndjsonStream(['{"delta":"partial"}\n{"error":"the assistant took too long to answer"}\n'])));
    const deltas = [];
    await expect(streamChat({ message: 'x', onDelta: (d) => deltas.push(d) }))
      .rejects.toThrow('took too long');
    expect(deltas).toEqual(['partial']);
  });

  it('rejects when the stream ends without done', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => ndjsonStream(['{"delta":"cut off"}\n'])));
    await expect(streamChat({ message: 'x', onDelta: () => {} })).rejects.toThrow('stopped unexpectedly');
  });
});
