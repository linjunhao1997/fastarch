/**
 * 一次性 exec 弹窗：容器与 Pod 共用。
 * 平台只提供「一次性命令」而非交互式 shell（无 TTY），命令按空白切分后逐段传给
 * Docker exec / k8s exec，因此含管道、重定向的复合命令需要显式写成
 * `sh -lc "..."`（各段由空白切分，简单场景足够）。
 */
import { useState } from 'react';
import { Alert, App, Input, Modal, Space, Typography } from 'antd';
import type { ExecResult } from '@/cd/types/cd';

const { Text } = Typography;

interface ExecModalProps {
  open: boolean;
  title: string;
  onClose: () => void;
  run: (command: string[]) => Promise<ExecResult>;
}

function splitCommand(input: string): string[] {
  const tokens: string[] = [];
  let current = '';
  let quote: '"' | "'" | null = null;
  for (const ch of input.trim()) {
    if (quote) {
      if (ch === quote) quote = null;
      else current += ch;
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      continue;
    }
    if (/\s/.test(ch)) {
      if (current) {
        tokens.push(current);
        current = '';
      }
      continue;
    }
    current += ch;
  }
  if (current) tokens.push(current);
  return tokens;
}

export default function ExecModal({ open, title, onClose, run }: ExecModalProps) {
  const { message } = App.useApp();
  const [command, setCommand] = useState('');
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<ExecResult | null>(null);

  const execute = async () => {
    const tokens = splitCommand(command);
    if (tokens.length === 0) {
      message.warning('请输入要执行的命令');
      return;
    }
    setRunning(true);
    setResult(null);
    try {
      setResult(await run(tokens));
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setRunning(false);
    }
  };

  return (
    <Modal
      title={title}
      open={open}
      onCancel={onClose}
      onOk={execute}
      okText="执行"
      confirmLoading={running}
      width={760}
      destroyOnClose
    >
      <Space direction="vertical" style={{ width: '100%' }} size={12}>
        <Alert
          type="info"
          showIcon
          message="只支持一次性命令，不支持交互式 shell。复合命令请用 sh -lc “…” 包一层。"
        />
        <Input.TextArea
          rows={3}
          value={command}
          onChange={(e) => setCommand(e.target.value)}
          placeholder="例如：ls -la   或   sh -lc &quot;cat /etc/os-release | head -5&quot;"
          autoFocus
        />
        {result ? (
          <Space direction="vertical" style={{ width: '100%' }} size={6}>
            <Text type="secondary">退出码：{result.exitCode}</Text>
            <pre
              style={{
                margin: 0,
                padding: 12,
                maxHeight: 320,
                overflow: 'auto',
                background: '#0b1020',
                color: '#d7e2ff',
                fontSize: 12,
                borderRadius: 8,
                whiteSpace: 'pre-wrap',
                wordBreak: 'break-all',
              }}
            >
              {result.stdout || '（无标准输出）'}
              {result.stderr ? `\n--- stderr ---\n${result.stderr}` : ''}
            </pre>
          </Space>
        ) : null}
      </Space>
    </Modal>
  );
}
