/**
 * 字典下拉数据源（共享）：按字典类型 code 取条目，供业务页面的下拉/标签使用。
 *
 * 目的：枚举不写死在前端。新增/停用一个选项只要在「字典管理」里配，页面立刻生效，
 * 不需要改代码发版。调用方决定用哪组条目：
 *   - options     只含启用项，用于「新建/发送」这类只能选可用值的下拉
 *   - allOptions  含停用项，用于「筛选历史数据」这类要能筛到旧值的下拉
 *   - labelOf     单个 value 转展示文案，字典里没有就回退原值，避免露 code
 */
import { useCallback, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { dictApi } from '@/shared/api/menu-dict-api';
import type { DictItem } from '@/shared/types';

export interface DictOption {
  value: string;
  label: string;
}

export function useDictOptions(typeCode: string) {
  const query = useQuery({
    queryKey: ['dict', 'items', typeCode],
    queryFn: async (): Promise<DictItem[]> => {
      // listTypes 的 keyword 是模糊匹配，再按 code 精确挑一次，避免匹配到别的类型。
      const types = await dictApi.listTypes(1, 50, typeCode);
      const type = types.dictTypes.find((item) => item.code === typeCode);
      if (!type) return [];
      const res = await dictApi.listItems(type.id, 1, 200);
      return [...res.dictItems].sort((a, b) => a.sort - b.sort);
    },
    staleTime: 5 * 60 * 1000,
  });

  const items = useMemo(() => query.data ?? [], [query.data]);

  const options = useMemo<DictOption[]>(
    () => items.filter((item) => item.status !== 'disabled').map((item) => ({ value: item.value, label: item.label })),
    [items],
  );

  const allOptions = useMemo<DictOption[]>(
    () => items.map((item) => ({ value: item.value, label: item.label })),
    [items],
  );

  const labelOf = useCallback(
    (value?: string) => (value ? items.find((item) => item.value === value)?.label ?? value : '—'),
    [items],
  );

  return {
    items,
    options,
    allOptions,
    labelOf,
    isLoading: query.isLoading,
    refetch: query.refetch,
  };
}
