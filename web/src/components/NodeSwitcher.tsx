import { useId, useRef, useState } from 'react';
import { Check, ChevronsUpDown, Network, Search, Server } from 'lucide-react';
import type { FleetNode } from '../api/client';
import { useNode } from '../contexts/NodeContext';
import { cn, Input } from './UI';

interface Props {
  nodes: FleetNode[];
  onSelect: (id: string | null) => void;
}

export const nodeStates = {
  online: ['在线', 'bg-success', 'text-success-fg'],
  stale: ['指标过期', 'bg-warning', 'text-warning-fg'],
  offline: ['离线', 'bg-fg-3', 'text-fg-2'],
  pending: ['待接入', 'bg-fg-3', 'text-fg-2'],
  revoked: ['已吊销', 'bg-danger', 'text-danger-fg'],
};

function NodeLabel({ node, localOS }: { node?: FleetNode; localOS?: string }) {
  const [label, color] = nodeStates[node?.status ?? 'online'];
  const os = node ? node.os : localOS;
  const Icon = node ? Server : Network;
  return (
    <>
      <span className={cn('relative grid size-8 shrink-0 place-items-center rounded-lg border',
        node ? 'border-line bg-surface text-fg-2' : 'border-brand/15 bg-brand-soft text-brand-fg')}>
        <Icon className="size-4" />
        <span className={cn('absolute -bottom-0.5 -right-0.5 size-2.5 rounded-full border-2 border-surface', color)} />
      </span>
      <span className="min-w-0 flex-1 text-left">
        <span className="block truncate font-medium" title={node?.name}>{node?.name ?? '本机（主控）'}</span>
        <span className="block truncate text-[11px] leading-4 text-fg-2 capitalize">{[label, os].filter(Boolean).join(' · ')}</span>
      </span>
    </>
  );
}

export function NodeSwitcher({ nodes, onSelect }: Props) {
  const { nodeId, capabilities } = useNode();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const trigger = useRef<HTMLButtonElement>(null);
  const listId = useId();
  const selected = nodes.find(n => n.id === nodeId);
  const localOS = nodeId ? undefined : capabilities?.os;
  const search = nodes.length > 5;
  const matches = nodes.filter(n => !search || n.name.toLowerCase().includes(query.trim().toLowerCase()));
  const close = () => { setOpen(false); setQuery(''); };

  return (
    <div
      className="relative mx-3 mt-3 shrink-0 text-[13px]"
      onBlur={e => { if (!e.currentTarget.contains(e.relatedTarget)) close(); }}
      onKeyDown={e => {
        if (e.key === 'Escape' && open) {
          close();
          trigger.current?.focus();
        }
        if (open && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
          e.preventDefault();
          const items = Array.from(e.currentTarget.querySelectorAll<HTMLButtonElement>('button[aria-pressed]'));
          const index = items.indexOf(e.target as HTMLButtonElement);
          const next = e.key === 'ArrowDown' ? index + 1 : index <= 0 ? items.length - 1 : index - 1;
          items[next % items.length]?.focus();
        }
      }}
    >
      <button
        ref={trigger} type="button" aria-label={`切换节点，当前为${selected?.name ?? '本机主控'}`}
        aria-expanded={open} aria-controls={open ? listId : undefined} onClick={() => open ? close() : setOpen(true)}
        className="flex w-full cursor-pointer items-center gap-2.5 rounded-lg border border-line bg-surface-2/70 p-2.5 shadow-xs transition-colors hover:border-line-strong aria-expanded:border-brand/50 focus-visible:outline-brand"
      >
        <NodeLabel node={selected} localOS={localOS} />
        <ChevronsUpDown className="size-3.5 text-fg-2 shrink-0" />
      </button>
      {open && (
        <div id={listId} className="absolute z-20 left-0 top-full mt-1.5 w-60 max-w-[calc(100vw-1.5rem)] origin-top-left rounded-xl bg-surface border border-line shadow-xl p-1.5 animate-dialog max-h-[50dvh] overflow-y-auto overscroll-contain">
          {search && <div className="mb-1.5"><Input autoFocus icon={Search} size="sm" aria-label="搜索节点" placeholder="搜索节点" value={query} onChange={e => setQuery(e.target.value)} /></div>}
          {[undefined, ...matches].map(node => {
            const id = node?.id ?? null;
            return (
              <button
                key={id ?? 'local'} type="button" aria-pressed={nodeId === id}
                className="w-full flex items-center gap-2.5 p-2 rounded-lg cursor-pointer transition-colors hover:bg-surface-2 aria-pressed:bg-brand-soft focus-visible:outline-brand"
                onClick={() => { close(); trigger.current?.focus(); onSelect(id); }}
              >
                <NodeLabel node={node} localOS={localOS} />
                {nodeId === id && <Check className="size-4 text-brand-fg shrink-0" />}
              </button>
            );
          })}
          {!matches.length && search && <p className="py-3 text-center text-xs text-fg-2">没有匹配的受管节点</p>}
        </div>
      )}
    </div>
  );
}
