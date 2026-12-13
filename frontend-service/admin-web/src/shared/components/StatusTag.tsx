import { CheckCircleOutlined, ClockCircleOutlined, CloseCircleOutlined, MinusCircleOutlined } from '@ant-design/icons';
import { Tag } from 'antd';

/**
 * 跨控制台的状态标签：颜色、图标、中文文案集中在这里。
 * 业务页只传状态值，避免同一个 sent 在一处叫「已发送」、另一处叫「成功」。
 */
const STATUS_PRESET: Record<string, { label: string; color: string; icon?: React.ReactNode }> = {
  enabled: { label: '启用', color: 'success', icon: <CheckCircleOutlined /> },
  disabled: { label: '禁用', color: 'default', icon: <MinusCircleOutlined /> },
  sent: { label: '已发送', color: 'success', icon: <CheckCircleOutlined /> },
  pending: { label: '待处理', color: 'processing', icon: <ClockCircleOutlined /> },
  retrying: { label: '重试中', color: 'warning', icon: <ClockCircleOutlined /> },
  failed: { label: '失败', color: 'error', icon: <CloseCircleOutlined /> },
  ready: { label: '可开工', color: 'success' },
  blocked: { label: '被阻塞', color: 'warning' },
  in_progress: { label: '进行中', color: 'processing' },
  submitted: { label: '待确认', color: 'purple' },
  done: { label: '已完成', color: 'default' },
  discarded: { label: '已作废', color: 'error' },
  succeeded: { label: '成功', color: 'success' },
  running: { label: '运行中', color: 'processing' },
  awaiting_approval: { label: '待审批', color: 'warning' },
  rejected: { label: '已拒绝', color: 'error' },
  degraded: { label: '已降级', color: 'warning' },
};

interface StatusTagProps {
  status: string;
  /** 任务/运行等场景可以覆盖默认文案。 */
  label?: string;
}

export function StatusTag({ status, label }: StatusTagProps) {
  const preset = STATUS_PRESET[status] ?? { label: status, color: 'default' };
  return <Tag color={preset.color} icon={preset.icon}>{label ?? preset.label}</Tag>;
}
