import { useEffect, useRef } from 'react';

export function LogView({ text, placeholder }: { text: string; placeholder: string }) {
  const ref = useRef<HTMLPreElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.scrollTop = ref.current.scrollHeight;
  }, [text]);
  return (
    <pre ref={ref} className="h-[min(46vh,26rem)] overflow-auto rounded-lg bg-slate-950 p-4 text-slate-200 font-mono text-xs leading-5 whitespace-pre-wrap break-all">
      {text || placeholder}
    </pre>
  );
}
