import { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError } from '../api/client';
import type { Job } from '../api/types';

export interface ActiveJobEntry {
  jobId: string;
  accountId: string;
  label: string;
  job: Job | null;
  pollError: string | null;
}

const POLL_INTERVAL_MS = 1750;

/**
 * Polls active mutation jobs every 1.75s until succeeded/failed.
 * - Deduplicates by jobId so no duplicate intervals run.
 * - Keeps timersRef populated only with unfired pending timers so hidden->visible
 *   transitions always resume polling cleanly.
 * - Aborts in-flight requests and clears timers on clearAll / unmount.
 */
export function useJobPoller(onSettled: (job: Job) => void) {
  const [trackedJobs, setTrackedJobs] = useState<ActiveJobEntry[]>([]);
  const timersRef = useRef<Map<string, number>>(new Map());
  const abortsRef = useRef<Map<string, AbortController>>(new Map());
  const activeIdsRef = useRef<Set<string>>(new Set());
  const onSettledRef = useRef(onSettled);
  onSettledRef.current = onSettled;

  const clearTimer = useCallback((jobId: string) => {
    const timer = timersRef.current.get(jobId);
    if (timer !== undefined) {
      window.clearTimeout(timer);
      timersRef.current.delete(jobId);
    }
  }, []);

  const stopJob = useCallback(
    (jobId: string) => {
      activeIdsRef.current.delete(jobId);
      clearTimer(jobId);
      const ctrl = abortsRef.current.get(jobId);
      if (ctrl) {
        ctrl.abort();
        abortsRef.current.delete(jobId);
      }
    },
    [clearTimer],
  );

  const scheduleNext = useCallback(
    (jobId: string, pollFn: (id: string) => Promise<void>) => {
      if (!activeIdsRef.current.has(jobId) || document.hidden) return;
      clearTimer(jobId);
      const timer = window.setTimeout(() => {
        timersRef.current.delete(jobId);
        void pollFn(jobId);
      }, POLL_INTERVAL_MS);
      timersRef.current.set(jobId, timer);
    },
    [clearTimer],
  );

  const pollOnce = useCallback(
    async (jobId: string) => {
      timersRef.current.delete(jobId);
      if (!activeIdsRef.current.has(jobId) || document.hidden) return;

      const prevCtrl = abortsRef.current.get(jobId);
      if (prevCtrl) prevCtrl.abort();
      const ctrl = new AbortController();
      abortsRef.current.set(jobId, ctrl);

      try {
        const job = await api.getJob(jobId, ctrl.signal);
        if (!activeIdsRef.current.has(jobId)) return;

        setTrackedJobs((prev) =>
          prev.map((item) =>
            item.jobId === jobId ? { ...item, job, pollError: null } : item,
          ),
        );

        if (job.status === 'succeeded' || job.status === 'failed') {
          stopJob(jobId);
          onSettledRef.current(job);
          return;
        }
      } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') {
          return;
        }
        const message =
          err instanceof ApiError
            ? `${err.message}${err.requestId ? ` (${err.requestId})` : ''}`
            : 'Không thể kiểm tra trạng thái tác vụ';
        setTrackedJobs((prev) =>
          prev.map((item) =>
            item.jobId === jobId ? { ...item, pollError: message } : item,
          ),
        );
      }

      scheduleNext(jobId, pollOnce);
    },
    [scheduleNext, stopJob],
  );

  const trackJob = useCallback(
    (jobId: string, accountId: string, label: string) => {
      if (activeIdsRef.current.has(jobId)) return;
      activeIdsRef.current.add(jobId);
      setTrackedJobs((prev) => [
        { jobId, accountId, label, job: null, pollError: null },
        ...prev.filter((item) => item.jobId !== jobId),
      ]);
      scheduleNext(jobId, pollOnce);
    },
    [pollOnce, scheduleNext],
  );

  const dismissJob = useCallback(
    (jobId: string) => {
      stopJob(jobId);
      setTrackedJobs((prev) => prev.filter((item) => item.jobId !== jobId));
    },
    [stopJob],
  );

  const clearAll = useCallback(() => {
    for (const jobId of Array.from(activeIdsRef.current)) {
      stopJob(jobId);
    }
    setTrackedJobs([]);
  }, [stopJob]);

  useEffect(() => {
    const handleVisibility = () => {
      if (document.hidden) {
        for (const jobId of Array.from(timersRef.current.keys())) {
          clearTimer(jobId);
        }
        for (const [jobId, ctrl] of abortsRef.current.entries()) {
          ctrl.abort();
          abortsRef.current.delete(jobId);
        }
      } else {
        for (const jobId of Array.from(activeIdsRef.current)) {
          if (!timersRef.current.has(jobId)) {
            void pollOnce(jobId);
          }
        }
      }
    };
    document.addEventListener('visibilitychange', handleVisibility);
    return () => {
      document.removeEventListener('visibilitychange', handleVisibility);
      clearAll();
    };
  }, [clearAll, clearTimer, pollOnce]);

  return { trackedJobs, trackJob, dismissJob, clearAll };
}
