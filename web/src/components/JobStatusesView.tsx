import { useCallback, useEffect, useState } from "react";
import { Link } from "wouter";
import { api } from "../api";
import type { InstanceBackupSchedule, JobStatus } from "../types";
import {
  formatDate,
  formatRelativeTime,
  getStatusColor,
  getStatusLabel,
} from "../utils";
import { RunNowButton } from "./RunNowButton";

interface JobStatusesViewProps {
  instanceId: string;
}

export function JobStatusesView({ instanceId }: JobStatusesViewProps) {
  const [jobs, setJobs] = useState<JobStatus[]>([]);
  const [schedules, setSchedules] = useState<InstanceBackupSchedule[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const loadJobs = useCallback(async () => {
    try {
      const [data, allSchedules] = await Promise.all([
        api.getJobStatus(instanceId),
        api.getSchedules(),
      ]);
      setJobs(data.sort((a, b) => b.iid - a.iid)); // Sort by iid descending
      // Nodes that have this instance configured (one in single-node mode)
      setSchedules(allSchedules.filter((s) => s.instanceId === instanceId));
      setError(null);
    } catch (err) {
      setError(
        err instanceof Error ? err.message : "Failed to load job statuses",
      );
    } finally {
      setLoading(false);
    }
  }, [instanceId]);

  useEffect(() => {
    loadJobs();
    const interval = setInterval(loadJobs, 10000); // Refresh every 10s
    return () => clearInterval(interval);
  }, [instanceId, loadJobs]);

  if (loading) {
    return (
      <div className="flex items-center justify-center min-h-screen">
        <div className="text-gray-500">Loading job statuses...</div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="flex items-center justify-center min-h-screen">
        <div className="text-red-600">Error: {error}</div>
      </div>
    );
  }

  return (
    <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-8">
      <div className="mb-8">
        <Link
          to="/"
          className="text-blue-600 hover:text-blue-800 mb-4 inline-block"
        >
          ← Back to Schedules
        </Link>
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <h1 className="text-3xl font-bold text-gray-900">
              Backup Jobs: {instanceId}
            </h1>
            <p className="mt-2 text-gray-600">
              History of backup jobs for this instance
            </p>
          </div>
          {schedules.length > 0 && (
            <div className="flex flex-col items-end gap-2">
              {schedules.map((schedule) => (
                <RunNowButton
                  key={schedule.nodeUrl ?? "local"}
                  instanceId={instanceId}
                  nodeUrl={schedule.nodeUrl}
                  running={schedule.latestJobStatus === "in_progress"}
                  label={
                    schedules.length > 1
                      ? `Run now on ${schedule.nodeName ?? "local node"}`
                      : "Run now"
                  }
                  onTriggered={() => setTimeout(loadJobs, 3000)}
                />
              ))}
            </div>
          )}
        </div>
        {jobs.length > 0 &&
          (() => {
            const nodes = [
              ...new Set(jobs.map((j) => j.nodeName).filter(Boolean)),
            ];
            if (nodes.length > 1) {
              return (
                <p className="mt-1 text-sm text-blue-600">
                  Showing jobs from {nodes.length} node(s): {nodes.join(", ")}
                </p>
              );
            }
            return null;
          })()}
      </div>

      {jobs.length === 0 ? (
        <div className="text-center py-12 bg-white rounded-lg shadow">
          <p className="text-gray-500">
            No backup jobs found for this instance
          </p>
        </div>
      ) : (
        <div className="bg-white shadow overflow-hidden sm:rounded-lg">
          <table className="min-w-full divide-y divide-gray-200">
            <thead className="bg-gray-50">
              <tr>
                <th className="px-6 py-3 text-left text-xs font-medium text-gray-500 uppercase tracking-wider">
                  Job #
                </th>
                <th className="px-6 py-3 text-left text-xs font-medium text-gray-500 uppercase tracking-wider">
                  Node
                </th>
                <th className="px-6 py-3 text-left text-xs font-medium text-gray-500 uppercase tracking-wider">
                  Status
                </th>
                <th className="px-6 py-3 text-left text-xs font-medium text-gray-500 uppercase tracking-wider">
                  Targets
                </th>
                <th className="px-6 py-3 text-left text-xs font-medium text-gray-500 uppercase tracking-wider">
                  Started
                </th>
                <th className="px-6 py-3 text-left text-xs font-medium text-gray-500 uppercase tracking-wider">
                  Completed
                </th>
                <th className="px-6 py-3 text-left text-xs font-medium text-gray-500 uppercase tracking-wider">
                  Actions
                </th>
              </tr>
            </thead>
            <tbody className="bg-white divide-y divide-gray-200">
              {jobs.map((job) => (
                <tr key={job.id} className="hover:bg-gray-50">
                  <td className="px-6 py-4 whitespace-nowrap text-sm font-medium text-gray-900">
                    #{job.iid}
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap text-sm text-gray-500">
                    {job.nodeName && (
                      <span className="inline-flex items-center px-2 py-0.5 rounded text-xs font-medium bg-blue-100 text-blue-800">
                        {job.nodeName}
                      </span>
                    )}
                    {!job.nodeName && (
                      <span className="text-gray-400">Local</span>
                    )}
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap">
                    <span
                      className={`inline-flex px-2 py-1 text-xs font-semibold rounded-full ${getStatusColor(
                        job.status,
                      )}`}
                    >
                      {getStatusLabel(job.status)}
                    </span>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap text-sm text-gray-500">
                    {job.lastTargetsSuccessful} / {job.lastTargetsTotal}
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap text-sm text-gray-500">
                    <div>{formatRelativeTime(job.lastStartedAt)}</div>
                    <div className="text-xs text-gray-400">
                      {formatDate(job.lastStartedAt)}
                    </div>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap text-sm text-gray-500">
                    <div>{formatRelativeTime(job.lastCompletedAt)}</div>
                    <div className="text-xs text-gray-400">
                      {formatDate(job.lastCompletedAt)}
                    </div>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap text-sm">
                    <Link
                      to={`/instance/${instanceId}/job/${job.id}`}
                      className="text-blue-600 hover:text-blue-800 font-medium"
                    >
                      View Details
                    </Link>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
