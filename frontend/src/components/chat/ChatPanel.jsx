import { useEffect, useRef, useState } from 'react';
import { useMatch } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  IconSparkles, IconX, IconArrowUp, IconPlayerStopFilled, IconAlertCircle,
} from '@tabler/icons-react';
import { getChatStatus, streamChat } from '../../api/chat';
import { useProjects } from '../../hooks/useTasks';

const PROJECT_SUGGESTIONS = [
  'What should I work on next?',
  'Which tasks are overdue or blocked?',
  'Summarize this project in 3 bullets',
];
const DASHBOARD_SUGGESTIONS = [
  'Which project needs attention?',
  'How many tasks are overdue?',
  'Give me a status summary',
];
const HISTORY_TURNS = 10;

/**
 * Floating AI assistant. Context-aware: on /projects/:id it answers about that
 * project's tasks; elsewhere it answers about all projects. Answers stream in
 * token by token from the self-hosted model.
 */
export function ChatPanel() {
  const [open, setOpen] = useState(false);
  const [messages, setMessages] = useState([]); // {role, content, error?}
  const [input, setInput] = useState('');
  const [streaming, setStreaming] = useState(false);
  const abortRef = useRef(null);
  const listRef = useRef(null);
  const inputRef = useRef(null);

  const projectMatch = useMatch('/projects/:id/*');
  const projectId = projectMatch ? Number(projectMatch.params.id) : 0;
  const { data: projectsData } = useProjects();
  const project = projectsData?.projects?.find((p) => p.id === projectId);

  const { data: status } = useQuery({
    queryKey: ['chat-status'],
    queryFn: getChatStatus,
    enabled: open,
    refetchInterval: open ? 30_000 : false,
    retry: false,
  });
  const ready = status?.available && status?.model_ready;

  // A new project means new context, so start a fresh conversation.
  useEffect(() => {
    abortRef.current?.abort();
    setMessages([]);
  }, [projectId]);

  useEffect(() => {
    const el = listRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [messages]);

  useEffect(() => {
    if (open) inputRef.current?.focus();
  }, [open]);

  async function send(text) {
    const message = text.trim();
    if (!message || streaming) return;

    const history = messages
      .filter((m) => !m.error && m.content)
      .slice(-HISTORY_TURNS)
      .map(({ role, content }) => ({ role, content }));

    setInput('');
    setMessages((prev) => [...prev, { role: 'user', content: message }, { role: 'assistant', content: '' }]);
    setStreaming(true);

    const controller = new AbortController();
    abortRef.current = controller;
    const patchLast = (fn) =>
      setMessages((prev) => [...prev.slice(0, -1), fn(prev[prev.length - 1])]);

    try {
      await streamChat({
        message,
        projectId,
        history,
        signal: controller.signal,
        onDelta: (delta) => patchLast((m) => ({ ...m, content: m.content + delta })),
      });
    } catch (err) {
      if (err.name !== 'AbortError') {
        patchLast((m) => ({ ...m, error: err.message || 'Something went wrong' }));
      }
    } finally {
      setStreaming(false);
      abortRef.current = null;
    }
  }

  function onKeyDown(e) {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      send(input);
    }
  }

  if (!open) {
    return (
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-label="Open AI assistant"
        className="fixed bottom-5 right-5 z-30 h-11 pl-3.5 pr-4 rounded-full flex items-center gap-2
                   bg-accent text-white text-[13px] font-medium shadow-lg shadow-accent/30
                   hover:bg-accent-hover transition"
      >
        <IconSparkles size={17} stroke={1.75} />
        Ask DevBoard
      </button>
    );
  }

  const suggestions = projectId ? PROJECT_SUGGESTIONS : DASHBOARD_SUGGESTIONS;

  return (
    <section
      role="dialog"
      aria-label="AI assistant"
      className="db-card fixed bottom-5 right-5 z-30 w-[380px] max-w-[calc(100vw-2.5rem)]
                 h-[540px] max-h-[calc(100vh-6rem)] flex flex-col shadow-2xl db-rise"
    >
      <header className="h-12 px-3.5 flex items-center gap-2 border-b border-ink-100 dark:border-white/10">
        <span className="h-7 w-7 rounded-full bg-accent-subtle dark:bg-accent/20 text-accent flex items-center justify-center">
          <IconSparkles size={15} stroke={1.75} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="text-[13px] font-semibold leading-tight">DevBoard Assistant</div>
          <div className="text-[11px] text-ink-400 truncate">
            {project ? `About ${project.name}` : 'About all projects'}
          </div>
        </div>
        <StatusDot status={status} />
        <button
          type="button"
          onClick={() => setOpen(false)}
          aria-label="Close assistant"
          className="h-7 w-7 rounded flex items-center justify-center text-ink-400 hover:text-ink-950
                     dark:hover:text-white hover:bg-ink-50 dark:hover:bg-white/5"
        >
          <IconX size={16} />
        </button>
      </header>

      <div ref={listRef} className="flex-1 overflow-y-auto px-3.5 py-3 space-y-3" aria-live="polite">
        {messages.length === 0 && (
          <div className="pt-6 text-center">
            <p className="text-[13px] text-ink-600 dark:text-ink-400 mb-4">
              Ask about {project ? 'this project’s' : 'your'} tasks, deadlines and blockers.
            </p>
            <div className="flex flex-col gap-2 items-center">
              {suggestions.map((s) => (
                <button
                  key={s}
                  type="button"
                  disabled={!ready}
                  onClick={() => send(s)}
                  className="text-[12px] px-3 py-1.5 rounded-full border border-ink-100 dark:border-white/10
                             text-ink-600 dark:text-ink-400 hover:border-accent hover:text-accent
                             disabled:opacity-50 disabled:hover:border-ink-100 disabled:hover:text-ink-600 transition"
                >
                  {s}
                </button>
              ))}
            </div>
          </div>
        )}

        {messages.map((m, i) => (
          <Message
            key={i}
            message={m}
            streaming={streaming && i === messages.length - 1 && m.role === 'assistant'}
          />
        ))}
      </div>

      <form
        onSubmit={(e) => { e.preventDefault(); send(input); }}
        className="p-2.5 border-t border-ink-100 dark:border-white/10 flex items-end gap-2"
      >
        <textarea
          ref={inputRef}
          rows={1}
          value={input}
          maxLength={2000}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={onKeyDown}
          placeholder={ready === false ? 'Assistant is offline' : 'Ask a question…'}
          aria-label="Message"
          className="db-input h-auto min-h-9 max-h-28 py-2 resize-none leading-5"
        />
        {streaming ? (
          <button
            type="button"
            onClick={() => abortRef.current?.abort()}
            aria-label="Stop generating"
            className="db-btn-secondary h-9 w-9 px-0 shrink-0"
          >
            <IconPlayerStopFilled size={14} />
          </button>
        ) : (
          <button
            type="submit"
            disabled={!input.trim()}
            aria-label="Send"
            className="db-btn-primary h-9 w-9 px-0 shrink-0 disabled:opacity-50"
          >
            <IconArrowUp size={16} stroke={2} />
          </button>
        )}
      </form>
    </section>
  );
}

function Message({ message, streaming }) {
  if (message.role === 'user') {
    return (
      <div className="flex justify-end">
        <div className="max-w-[85%] rounded-lg rounded-br-sm bg-accent text-white px-3 py-2 text-[13px] whitespace-pre-wrap">
          {message.content}
        </div>
      </div>
    );
  }
  return (
    <div className="flex justify-start">
      <div className="max-w-[90%] text-[13px] leading-relaxed whitespace-pre-wrap text-ink-950 dark:text-zinc-100">
        {message.content && (
          <span className={streaming ? 'streaming-cursor' : ''}>{message.content}</span>
        )}
        {!message.content && streaming && (
          <span className="text-ink-400 streaming-cursor">Thinking</span>
        )}
        {message.error && (
          <div role="alert" className="mt-1 flex items-center gap-1.5 text-[12px] text-danger">
            <IconAlertCircle size={14} /> {message.error}
          </div>
        )}
      </div>
    </div>
  );
}

function StatusDot({ status }) {
  let color = 'bg-ink-100';
  let label = 'Checking…';
  if (status) {
    if (status.available && status.model_ready) { color = 'bg-success'; label = `Online · ${status.model}`; }
    else if (status.available) { color = 'bg-warning'; label = `Model ${status.model} not pulled`; }
    else { color = 'bg-danger'; label = 'Offline'; }
  }
  return (
    <span title={label} aria-label={label} className="flex items-center">
      <span className={`h-2 w-2 rounded-full ${color}`} />
    </span>
  );
}
