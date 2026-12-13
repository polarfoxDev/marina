import { useEffect, useState } from "react";
import { Link } from "wouter";
import { api } from "../api";
import type { MeshNode } from "../types";
import { formatRelativeTime, getStatusColor, getStatusLabel } from "../utils";
import { TargetBadge } from "./TargetBadge";

// Rough overview of every node in the mesh: reachability, Marina version and
// which backups it runs.
export function MeshView() {
  const [nodes, setNodes] = useState<MeshNode[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    loadMesh();
    const interval = setInterval(loadMesh, 30000); // Refresh every 30s
    return () => clearInterval(interval);
  }, []);

  async function loadMesh() {
    try {
      const data = await api.getMesh();
      setNodes(data.nodes);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load mesh");
    } finally {
      setLoading(false);
    }
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center min-h-screen">
        <div className="text-gray-500">Loading mesh...</div>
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

  const localVersion = nodes.find((n) => n.local)?.version;
  const onlineCount = nodes.filter((n) => n.online).length;

  return (
    <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-8">
      <div className="mb-8">
        <h1 className="text-3xl font-bold text-gray-900">Mesh</h1>
        <p className="mt-2 text-gray-600">
          {onlineCount} of {nodes.length} node(s) online
        </p>
      </div>

      <div className="grid gap-6 md:grid-cols-2">
        {nodes.map((node) => {
          const versionDiffers =
            node.online && !!node.version && node.version !== localVersion;
          return (
            <div
              key={node.nodeUrl ?? "local"}
              className="bg-white rounded-lg shadow p-6"
            >
              <div className="flex items-start justify-between gap-4">
                <div className="min-w-0">
                  <h2 className="text-xl font-semibold text-gray-900 truncate">
                    {node.nodeName}
                    {node.local && (
                      <span className="ml-2 text-xs font-medium text-gray-500">
                        (this node)
                      </span>
                    )}
                  </h2>
                  {node.nodeUrl && node.nodeUrl !== node.nodeName && (
                    <p className="text-xs text-gray-400 font-mono truncate">
                      {node.nodeUrl}
                    </p>
                  )}
                </div>
                <span
                  className={`inline-flex shrink-0 items-center gap-1.5 px-2 py-1 text-xs font-semibold rounded-full ${
                    node.online
                      ? "text-green-700 bg-green-100"
                      : "text-red-700 bg-red-100"
                  }`}
                >
                  <span
                    className={`h-2 w-2 rounded-full ${
                      node.online ? "bg-green-500" : "bg-red-500"
                    }`}
                  />
                  {node.online ? "Online" : "Offline"}
                </span>
              </div>

              <div className="mt-3 text-sm">
                <span className="text-gray-500">Version:</span>
                <span
                  className={`ml-2 font-mono ${
                    versionDiffers ? "text-amber-700" : "text-gray-900"
                  }`}
                  title={
                    versionDiffers
                      ? `Differs from this node (${localVersion})`
                      : undefined
                  }
                >
                  {node.version || "unknown"}
                </span>
                {versionDiffers && (
                  <span className="ml-2 text-xs text-amber-700">
                    differs from this node
                  </span>
                )}
              </div>

              {node.error && (
                <p className="mt-2 text-sm text-red-600 break-words">
                  {node.error}
                </p>
              )}

              {node.online && (
                <div className="mt-4 pt-4 border-t border-gray-200">
                  <div className="text-xs text-gray-500 mb-2">
                    {node.instances.length} backup instance(s)
                  </div>
                  {node.instances.length === 0 ? (
                    <p className="text-sm text-gray-400">
                      No backups configured
                    </p>
                  ) : (
                    <ul className="space-y-3">
                      {node.instances.map((inst) => (
                        <li key={inst.instanceId}>
                          <div className="flex items-center justify-between gap-2">
                            <Link
                              to={`/instance/${inst.instanceId}`}
                              className="font-medium text-gray-900 hover:text-blue-600 truncate"
                            >
                              {inst.instanceId}
                            </Link>
                            <span className="flex shrink-0 items-center gap-2">
                              {inst.latestJobCompletedAt && (
                                <span className="text-xs text-gray-400">
                                  {formatRelativeTime(inst.latestJobCompletedAt)}
                                </span>
                              )}
                              <span
                                className={`inline-flex px-2 py-0.5 text-xs font-semibold rounded-full ${
                                  inst.latestJobStatus
                                    ? getStatusColor(inst.latestJobStatus)
                                    : "text-gray-700 bg-gray-100"
                                }`}
                              >
                                {inst.latestJobStatus
                                  ? getStatusLabel(inst.latestJobStatus)
                                  : "Scheduled"}
                              </span>
                            </span>
                          </div>
                          {inst.targetIds.length > 0 && (
                            <div className="mt-1 flex flex-wrap gap-1">
                              {inst.targetIds.map((targetId) => (
                                <TargetBadge key={targetId} targetId={targetId} />
                              ))}
                            </div>
                          )}
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}
