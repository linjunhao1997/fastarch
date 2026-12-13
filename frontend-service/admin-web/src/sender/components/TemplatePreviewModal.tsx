import { useEffect, useMemo, useState } from 'react';
import { Alert, App, Button, Card, Input, Modal, Select, Space, Tag, Typography } from 'antd';
import { SendOutlined } from '@ant-design/icons';
import { channelApi, messageApi } from '@/sender/api/sender';
import type { MessageChannel, MessageTemplate } from '@/sender/types/sender';

const { Text, Paragraph } = Typography;

// 兼容两种占位写法：{{name}}（前端约定）与 {name}（历史种子模板，如默认模板 {content}）。
// 只识别不含空白的变量名，避免把正文里的普通花括号当成变量。
const VARIABLE_RE = /\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}|\{([a-zA-Z0-9_.-]+)\}/g;

function extractVariables(content: string): string[] {
  const variables = new Set<string>();
  for (const match of content.matchAll(VARIABLE_RE)) {
    const name = match[1] || match[2];
    if (name) variables.add(name);
  }
  return [...variables];
}

function renderContent(content: string, values: Record<string, string>): string {
  return content.replace(VARIABLE_RE, (match, doubleName: string | undefined, singleName: string | undefined) => {
    const name = doubleName || singleName;
    return name ? values[name] || match : match;
  });
}

interface TemplatePreviewModalProps {
  open: boolean;
  template: MessageTemplate | null;
  canSend: boolean;
  onClose: () => void;
}

/**
 * 模板预览与测试发送。
 *
 * 变量约定为 {{name}} / {name}；预览在前端渲染，真正发送交给服务端：
 * 传 templateCode + variables，由 sender 读模板渲染后按所选渠道投递并留痕。
 */
export function TemplatePreviewModal({ open, template, canSend, onClose }: TemplatePreviewModalProps) {
  const { message } = App.useApp();
  const [recipient, setRecipient] = useState('');
  const [values, setValues] = useState<Record<string, string>>({});
  const [sending, setSending] = useState(false);
  const [channels, setChannels] = useState<MessageChannel[]>([]);
  const [channel, setChannel] = useState<string>('test');

  const variables = useMemo(() => extractVariables(template?.content ?? ''), [template?.content]);
  const rendered = useMemo(
    () => renderContent(template?.content ?? '', values),
    [template?.content, values],
  );
  const missing = variables.filter((name) => !values[name]?.trim());

  // 模板绑了渠道就只能发到绑定的那几个（顺序即优先级）；历史模板没绑定则允许全部 + test。
  const boundChannels = useMemo(() => template?.channels ?? [], [template?.channels]);
  const channelOptions = useMemo(() => {
    if (boundChannels.length > 0) {
      return boundChannels.map((code) => {
        const hit = channels.find((c) => c.code === code);
        return { value: code, label: hit ? `${hit.name}（${code}）` : `${code}（已停用或不存在）` };
      });
    }
    return [
      { value: 'test', label: 'test（仅留痕，不真实投递）' },
      ...channels.map((c) => ({ value: c.code, label: `${c.name}（${c.code}）` })),
    ];
  }, [boundChannels, channels]);

  useEffect(() => {
    if (!open) return;
    setRecipient('');
    setValues({});
    setChannel(boundChannels[0] ?? 'test');
    let alive = true;
    channelApi.list({ currentPage: 1, pageSize: 100 })
      .then((res) => {
        if (!alive) return;
        setChannels((res.channels ?? []).filter((c) => c.enabled));
      })
      .catch(() => setChannels([]));
    return () => { alive = false; };
  }, [open, template?.id]);

  const handleTestSend = async () => {
    if (!template || !recipient.trim() || missing.length > 0) return;
    setSending(true);
    try {
      const record = await messageApi.send({
        recipient: recipient.trim(),
        templateCode: template.code,
        channel,
        variables: values,
      });
      if (record.sendStatus === 'failed') {
        message.error(`投递失败：${record.failReason || '渠道拒绝'}`);
      } else {
        message.success(`已通过 ${channel} 向 ${recipient.trim()} 发送测试消息`);
      }
    } catch (error) {
      message.error(error instanceof Error ? error.message : '测试发送失败');
    } finally {
      setSending(false);
    }
  };

  return (
    <Modal
      title={template ? `预览与测试 · ${template.name}` : '预览与测试'}
      open={open}
      onCancel={onClose}
      footer={null}
      width={640}
      destroyOnHidden
    >
      {template ? (
        <Space direction="vertical" size={14} style={{ width: '100%' }}>
          <Card size="small" title="渲染预览" styles={{ body: { background: '#f8fafc' } }}>
            <Paragraph style={{ margin: 0, whiteSpace: 'pre-wrap', fontSize: 13 }}>
              {rendered || '（模板内容为空）'}
            </Paragraph>
          </Card>

          {variables.length > 0 ? (
            <>
              <Text strong>变量</Text>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))', gap: 10 }}>
                {variables.map((name) => (
                  <div key={name}>
                    <Text type="secondary" style={{ fontSize: 12 }}>{`{{${name}}}`}</Text>
                    <Input
                      value={values[name] ?? ''}
                      placeholder={`填写 ${name}`}
                      onChange={(event) =>
                        setValues((prev) => ({ ...prev, [name]: event.target.value }))
                      }
                    />
                  </div>
                ))}
              </div>
              {missing.length > 0 ? (
                <Alert
                  type="warning"
                  showIcon
                  message={`还有 ${missing.length} 个变量未填写，测试发送前请补齐`}
                />
              ) : null}
            </>
          ) : (
            <Tag>该模板不含变量</Tag>
          )}

          <Card size="small" title="测试发送">
            <Space direction="vertical" size={8} style={{ width: '100%' }}>
              <Select
                style={{ width: '100%' }}
                value={channel}
                onChange={setChannel}
                options={channelOptions}
              />
              {boundChannels.length > 0 ? (
                <Text type="secondary" style={{ fontSize: 12 }}>
                  该模板只允许发往已绑定的渠道，可在模板「编辑」里调整。
                </Text>
              ) : null}
              <Space.Compact style={{ width: '100%' }}>
                <Input
                  value={recipient}
                  placeholder="接收对象，例如群名或邮箱"
                  onChange={(event) => setRecipient(event.target.value)}
                  onPressEnter={() => void handleTestSend()}
                />
                <Button
                  type="primary"
                  icon={<SendOutlined />}
                  loading={sending}
                  disabled={!canSend || !recipient.trim() || missing.length > 0}
                  onClick={() => void handleTestSend()}
                >
                  发送测试
                </Button>
              </Space.Compact>
            </Space>
            {channels.length === 0 ? (
              <Text type="secondary" style={{ display: 'block', fontSize: 12, marginTop: 8 }}>
                还没有启用的发送渠道，去「发送渠道」建一个就能真实投递。
              </Text>
            ) : null}
            {!canSend ? (
              <Text type="secondary" style={{ display: 'block', fontSize: 12, marginTop: 8 }}>
                当前账号没有发送权限，只能预览。
              </Text>
            ) : null}
          </Card>
        </Space>
      ) : null}
    </Modal>
  );
}

