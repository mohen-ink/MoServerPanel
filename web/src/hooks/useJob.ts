import { useEffect, useRef, useState } from 'react';
import { ApiError, Job, JobLogLine, NodeClient } from '../api/client';

export function useJob(api: NodeClient, jobId?: string, onFinish?: (job: Job) => void) {
  const [job, setJob] = useState<Job>();
  const [logs, setLogs] = useState<JobLogLine[]>([]);
  const [error, setError] = useState('');
  const [unavailable, setUnavailable] = useState(false);
  const callback = useRef(onFinish);
  callback.current = onFinish;

  useEffect(() => {
    setJob(undefined);
    setLogs([]);
    setError('');
    setUnavailable(false);
    if (!jobId) return;

    const controller = new AbortController();
    const { signal } = controller;
    let timer: number;
    let after = 0;
    const poll = async () => {
      try {
        const result = await api.job(jobId, after, signal);
        if (signal.aborted) return;
        setError('');
        setJob(result.job);
        if (result.logs.length) setLogs(lines => [...lines, ...result.logs].slice(-2000));
        after = result.nextSeq;
        if (result.job.state !== 'running') {
          callback.current?.(result.job);
          return;
        }
      } catch (err) {
        if (signal.aborted) return;
        setError((err as Error).message);
        if (err instanceof ApiError && [401, 403, 404].includes(err.status)) {
          setUnavailable(true);
          return;
        }
      }
      timer = window.setTimeout(poll, 1200);
    };
    poll();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [api, jobId]);

  return { job, logs, error, unavailable };
}
