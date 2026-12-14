import React from 'react';
import { ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight } from 'lucide-react';
import { Button, Select } from './UI';

export const Pagination: React.FC<{
  total: number;
  page: number;
  pageSize: number;
  pageSizeOptions?: number[];
  onPageChange: (page: number) => void;
  onPageSizeChange: (size: number) => void;
}> = ({
  total,
  page,
  pageSize,
  pageSizeOptions = [20, 50, 100],
  onPageChange,
  onPageSizeChange,
}) => {
  const totalPages = Math.max(1, Math.ceil(total / pageSize));
  const safePage = Math.min(Math.max(1, page), totalPages);
  const start = total === 0 ? 0 : (safePage - 1) * pageSize + 1;
  const end = Math.min(total, safePage * pageSize);

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 border-t border-line bg-surface-2/30 text-xs text-fg-2">
      <div className="flex items-center gap-3 tabular-nums">
        <span>
          显示 <strong className="text-fg font-medium">{start}-{end}</strong> / 共{' '}
          <strong className="text-fg font-medium">{total}</strong> 条
        </span>
        <div className="flex items-center gap-1.5">
          <span>每页</span>
          <Select
            size="sm"
            aria-label="每页条数"
            wrapperClassName="w-20"
            value={String(pageSize)}
            onChange={(e) => onPageSizeChange(Number(e.target.value))}
          >
            {pageSizeOptions.map((n) => (
              <option key={n} value={String(n)}>
                {n} 条
              </option>
            ))}
          </Select>
        </div>
      </div>

      <div className="flex items-center gap-1.5 tabular-nums">
        <Button
          size="sm"
          variant="ghost"
          icon={ChevronsLeft}
          disabled={safePage <= 1}
          title="首页"
          onClick={() => onPageChange(1)}
        />
        <Button
          size="sm"
          variant="secondary"
          icon={ChevronLeft}
          disabled={safePage <= 1}
          onClick={() => onPageChange(safePage - 1)}
        >
          上一页
        </Button>
        <span className="px-2 text-fg-2">
          第 <strong className="text-fg font-medium">{safePage}</strong> / {totalPages} 页
        </span>
        <Button
          size="sm"
          variant="secondary"
          icon={ChevronRight}
          disabled={safePage >= totalPages}
          onClick={() => onPageChange(safePage + 1)}
        >
          下一页
        </Button>
        <Button
          size="sm"
          variant="ghost"
          icon={ChevronsRight}
          disabled={safePage >= totalPages}
          title="末页"
          onClick={() => onPageChange(totalPages)}
        />
      </div>
    </div>
  );
};
