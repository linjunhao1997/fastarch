import { useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { Alert, App, Button, Form, Input } from 'antd';
import {
  ArrowRightOutlined,
  CheckCircleFilled,
  ClockCircleOutlined,
  DeploymentUnitOutlined,
  LockOutlined,
  MessageOutlined,
  SafetyCertificateOutlined,
  UnorderedListOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { authApi, profileApi } from '@/iam/api/iam';
import { CONSOLE_SELECT_PATH } from '@/app/routes';
import { clearConsole } from '@/shared/api/app-context';
import { clearRequestDataScope } from '@/shared/api/request';
import { useSubmitLock } from '@/shared/hooks/useSubmitLock';
import { buildSuccessMessage } from '@/shared/types/copywriting';
import './LoginPage.css';

function clearCookie(name: string): void {
  document.cookie = `${name}=; expires=Thu, 01 Jan 1970 00:00:00 UTC; path=/;`;
}

/** 后端错误优先展示原文；常见英文鉴权错误翻成登录页可读中文。 */
function friendlyLoginError(raw: string): string {
  const message = raw.trim();
  if (!message) return '登录失败，请检查账号和密码';
  if (/invalid account password|invalid credentials/i.test(message)) return '账号或密码不正确';
  if (/account.*(disabled|not enabled)|user.*disabled/i.test(message)) return '账号已停用，请联系管理员';
  if (/not admitted|application.*not.*access/i.test(message)) return '当前账号未接入该应用，请联系管理员';
  return message;
}

/**
 * 统一登录页：只由 IAM 校验凭据，登录成功后进入「工作台」。
 *
 * 左侧用工作台预览表达“登录之后有什么”，右侧只保留一条清晰的登录路径；
 * console 仍由工作台点击后锁定，登录阶段不预设业务范围。
 */
export default function LoginPage() {
  const [form] = Form.useForm();
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const { isSubmitting, run } = useSubmitLock();
  const queryClient = useQueryClient();
  const { message } = App.useApp();

  const onFinish = (values: { identifier: string; password: string }) => {
    setErrorMsg(null);
    run(async () => {
      const response = await authApi.login(values);
      if (!response) throw new Error('登录响应为空，请稍后重试');
      const token = response.accessToken;
      if (!token || token.trim().length === 0) throw new Error('登录响应格式错误：缺少有效的 token');

      // IAM 登录响应已下发 HttpOnly authorization Cookie；前端只持久化 bearer token
      // 供 API Authorization 头使用，不再写 JS 可读的 access_token Cookie。
      localStorage.setItem('access_token', token);
      clearCookie('access_token');
      clearConsole();
      clearRequestDataScope();

      try {
        const profile = await profileApi.get();
        queryClient.setQueryData(['profile', 'my'], profile);
      } catch {
        throw new Error('获取个人信息失败，请稍后重试或联系管理员');
      }

      window.location.href = CONSOLE_SELECT_PATH;
      message.success(buildSuccessMessage('登录'));
    }).catch((error) => {
      clearCookie('access_token');
      localStorage.removeItem('access_token');
      clearConsole();
      clearRequestDataScope();
      const errorMessage = friendlyLoginError(
        error instanceof Error ? error.message : '登录失败，请检查账号和密码',
      );
      setErrorMsg(errorMessage);
    });
  };

  return (
    <div className="login-page">
      <section className="login-hero" aria-label="FastArch 平台简介">
        <div className="login-hero__grid" aria-hidden="true" />
        <div className="login-brand">
          <span className="login-brand__mark">FA</span>
          <span className="login-brand__name">
            FastArch
            <small>统一工作平台</small>
          </span>
        </div>

        <div className="login-hero__copy">
          <span className="login-eyebrow">ONE ENTRY · ALL SERVICES</span>
          <h1>
            一个入口，
            <br />
            进入全部工作。
          </h1>
          <p>身份、任务、发布和消息不再分散在多个后台。登录一次，从工作台直达下一步。</p>
        </div>

        <div className="login-preview" aria-hidden="true">
          <div className="login-preview__head">
            <span>今天的工作台</span>
            <span className="login-preview__status">
              <CheckCircleFilled />
              统一登录已就绪
            </span>
          </div>
          <div className="login-preview__metrics">
            <div>
              <b>4</b>
              <span>待我处理</span>
            </div>
            <div>
              <b>2</b>
              <span>可开工</span>
            </div>
            <div>
              <b>1</b>
              <span>待审批</span>
            </div>
          </div>
          <div className="login-preview__flow">
            <span className="login-preview__flow-title">目标流水线</span>
            <div className="login-preview__steps">
              <span className="is-done">需求</span>
              <i />
              <span className="is-done">方案</span>
              <i />
              <span className="is-active">发布</span>
            </div>
          </div>
        </div>

        <div className="login-hero__services">
          <span><UnorderedListOutlined /> 任务工作台</span>
          <span><DeploymentUnitOutlined /> CICD</span>
          <span><MessageOutlined /> 消息中心</span>
        </div>
      </section>

      <main className="login-main">
        <div className="login-panel">
          <div className="login-mobile-brand">
            <span className="login-brand__mark">FA</span>
            <span>FastArch</span>
          </div>

          <div className="login-panel__head">
            <span className="login-eyebrow login-eyebrow--dark">WELCOME BACK</span>
            <h2>登录 FastArch</h2>
            <p>使用 IAM 账号进入你的工作台。</p>
          </div>

          <Form form={form} layout="vertical" requiredMark={false} onFinish={onFinish}>
            {errorMsg ? <Alert message={errorMsg} type="error" showIcon className="login-alert" /> : null}
            <Form.Item
              label="账号"
              name="identifier"
              rules={[{ required: true, message: '请输入用户名或邮箱' }]}
            >
              <Input
                prefix={<UserOutlined />}
                placeholder="用户名或邮箱"
                size="large"
                autoComplete="username"
              />
            </Form.Item>
            <Form.Item label="密码" name="password" rules={[{ required: true, message: '请输入密码' }]}>
              <Input.Password
                prefix={<LockOutlined />}
                placeholder="请输入密码"
                size="large"
                autoComplete="current-password"
              />
            </Form.Item>
            <Form.Item className="login-submit-item">
              <Button
                type="primary"
                htmlType="submit"
                loading={isSubmitting}
                block
                size="large"
                icon={<ArrowRightOutlined />}
                iconPosition="end"
                className="login-submit"
              >
                进入工作台
              </Button>
            </Form.Item>
          </Form>

          <div className="login-panel__trust">
            <SafetyCertificateOutlined />
            <span>统一身份认证 · 权限按角色生效</span>
          </div>
        </div>

        <footer className="login-footer">
          <span><ClockCircleOutlined /> FastArch · 内部系统，仅限授权账号访问</span>
          <span>无法登录？请联系系统管理员</span>
        </footer>
      </main>
    </div>
  );
}
