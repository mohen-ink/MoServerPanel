import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createNodeClient, FleetNode, NodeClient, PlatformCapabilities } from '../api/client';

interface NodeContextValue {
  nodeId: string | null;
  nodeName: string;
  isRemote: boolean;
  managedOnly: boolean;
  api: NodeClient;
  capabilities: PlatformCapabilities | null;
  capabilitiesLoading: boolean;
  capabilitiesError: string;
  reloadCapabilities: () => void;
}

const NodeContext = createContext<NodeContextValue | null>(null);

export function useNode() {
  const node = useContext(NodeContext);
  if (!node) throw new Error('useNode requires a NodeProvider');
  return node;
}

export function NodeProvider({ node, children }: { node?: FleetNode; children: ReactNode }) {
  const nodeId = node?.id ?? null;
  const api = useMemo(() => createNodeClient(nodeId), [nodeId]);
  const [capabilities, setCapabilities] = useState<PlatformCapabilities | null>(null);
  const [capabilitiesLoading, setLoading] = useState(true);
  const [capabilitiesError, setError] = useState('');
  const generation = useRef(0);
  const pending = useRef<AbortController | null>(null);

  const reloadCapabilities = useCallback(() => {
    pending.current?.abort();
    const controller = new AbortController();
    pending.current = controller;
    const seq = ++generation.current;
    setLoading(true);
    setError('');
    api.capabilities(controller.signal).then((caps) => {
      if (seq === generation.current) setCapabilities(caps);
    }).catch((err) => {
      if (seq === generation.current) setError(err.message || '获取节点信息失败');
    }).finally(() => {
      if (seq === generation.current) setLoading(false);
    });
  }, [api]);

  useEffect(() => {
    reloadCapabilities();
    return () => {
      generation.current++;
      pending.current?.abort();
    };
  }, [reloadCapabilities]);

  // Keep the settings page mounted while an upgrading node restarts.
  const online = node?.status === 'online' || node?.status === 'stale';
  const wasOnline = useRef(online);
  useEffect(() => {
    if (online && !wasOnline.current && capabilitiesError) reloadCapabilities();
    wasOnline.current = online;
  }, [online, capabilitiesError, reloadCapabilities]);

  return (
    <NodeContext.Provider value={{
      nodeId, nodeName: node?.name ?? '本机（主控）', isRemote: !!nodeId,
      managedOnly: node?.managedOnly ?? false, api, capabilities,
      capabilitiesLoading, capabilitiesError, reloadCapabilities,
    }}>
      {children}
    </NodeContext.Provider>
  );
}
