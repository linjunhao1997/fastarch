/**
 * 流式日志抽屉：容器日志、Pod 日志与镜像构建共用。
 * 调用方只负责提供「开始一条流」的函数，本组件负责累计、自动滚动与关闭时中断。
 */
import { useEffect, useRef, useState } from 'react';
import { Alert, Drawer, Space } from 'antd';
import type { StreamHandle } from '@/cd/api/cd';

interface StreamLogDrawerProps {
  title: string;
  open: boolean;
  onClose: () => void;
  /** 每次打开抽屉时调用一次；通过 onLine 推入文本，返回句柄用于中断 */
  start: (onLine: (text: string) => void) => StreamHandle;
  /** 提示语，用于说明「只看最后 N 行 / 跟随」等上下文 */
  hint?: string;
}

const MAX_LINES = 6000;

export default function StreamLogDrawer({ title, open, onClose, start, hint }: StreamLogDrawerProps) {
  const [lines, setLines] = useState<string[]>([]);
  const [error, setError] = useState('');
  const boxRef = useRef<HTMLPreElement>(null);

  useEffect(() => {
    if (!open) return undefined;
    setLines([]);
    setError('');
    const handle = start((text) => {
      setLines((prev) => {
        const next = prev.concat(text);
        return next.length > MAX_LINES ? next.slice(next.length - MAX_LINES) : next;
      });
    });
    handle.done.catch((e: Error) => setError(e.message || '日志流中断'));
    return () => handle.abort();
    // start 由调用方在每次打开时构造（可能闭包了当次参数），open 变化即重建
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  useEffect(() => {
    const box = boxRef.current;
    if (box) box.scrollTop = box.scrollHeight;
  }, [lines]);

  return (
    <Drawer
      title={title}
      open={open}
      onClose={onClose}
      width={880}
      destroyOnClose
      extra={null}
    >
      <Space direction="vertical" style={{ width: '100%' }} size={12}>
        {hint ? <Alert type="info" showIcon message={hint} /> : null}
        {error ? <Alert type="error" showIcon message={`日志流已断开：${error}`} /> : null}
        <pre
          ref={boxRef}
          style={{
            margin: 0,
            padding: 12,
            height: 'calc(100vh - 220px)',
            overflow: 'auto',
            background: '#0b1020',
            color: '#d7e2ff',
            fontSize: 12,
            lineHeight: 1.6,
            borderRadius: 8,
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-all',
          }}
        >
          {lines.length === 0 ? '（等待日志输出…）' : lines.join('\n')}
        </pre>
      </Space>
    </Drawer>
  );
}
