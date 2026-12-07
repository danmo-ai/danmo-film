import { api, type JobDonePayload } from './api';

/**
 * Wait helpers for Film jobs. Every generation flow ends here: the browser only
 * observes authoritative job state, so a closed tab never loses work.
 */
export function waitForJob(jobId: string): Promise<JobDonePayload> {
  return new Promise((resolve, reject) => {
    api.jobs.stream(jobId, {
      onDone: (done) => {
        if (done.status === 'completed') {
          resolve(done);
          return;
        }
        reject(new Error(done.error || `job ${jobId} ${done.status}`));
      },
      onError: () => reject(new Error('connection lost')),
    });
  });
}

/** Wait for the first projected asset of an image/audio job. */
export async function waitForJobAsset(jobId: string): Promise<{ assetId: string | null; done: JobDonePayload }> {
  const done = await waitForJob(jobId);
  return { assetId: done.asset_ids?.[0] ?? null, done };
}
