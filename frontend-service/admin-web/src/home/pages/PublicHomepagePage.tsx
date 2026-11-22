import { useCallback, useEffect, useState, type CSSProperties } from 'react';
import { Button, Spin } from 'antd';
import HomepagePreview from '@/home/pages/HomepagePreview';
import {
  normalizeHomepageContent,
  type HomepageContent,
  type PublishedHomepageRecord,
} from '@/home/types/homepage';

const META_KEYS = [
  { selector: 'meta[name="description"]', attr: 'name', key: 'description' },
  { selector: 'meta[name="keywords"]', attr: 'name', key: 'keywords' },
  { selector: 'meta[property="og:title"]', attr: 'property', key: 'og:title' },
  { selector: 'meta[property="og:description"]', attr: 'property', key: 'og:description' },
  { selector: 'meta[property="og:image"]', attr: 'property', key: 'og:image' },
  { selector: 'meta[property="og:url"]', attr: 'property', key: 'og:url' },
];

function setMeta(attr: string, key: string, content: string) {
  let el = document.head.querySelector<HTMLMetaElement>(`meta[${attr}="${key}"]`);
  if (!content) {
    el?.remove();
    return;
  }
  if (!el) {
    el = document.createElement('meta');
    el.setAttribute(attr, key);
    document.head.appendChild(el);
  }
  el.setAttribute('content', content);
}

function setCanonical(url: string) {
  let el = document.head.querySelector<HTMLLinkElement>('link[rel="canonical"]');
  if (!url) {
    el?.remove();
    return;
  }
  if (!el) {
    el = document.createElement('link');
    el.setAttribute('rel', 'canonical');
    document.head.appendChild(el);
  }
  el.setAttribute('href', url);
}

function applyHomepageMeta(content: HomepageContent) {
  const title = content.seo.title || content.brandName;
  const description = content.seo.description || content.hero.subtitle;
  const ogUrl = content.seo.canonicalUrl || window.location.href;
  document.title = title;
  setMeta('name', 'description', description);
  setMeta('name', 'keywords', content.seo.keywords);
  setMeta('property', 'og:title', title);
  setMeta('property', 'og:description', description);
  setMeta('property', 'og:image', content.seo.ogImageUrl);
  setMeta('property', 'og:url', ogUrl);
  setCanonical(content.seo.canonicalUrl);
}

function clearHomepageMeta() {
  document.title = '企业官网';
  for (const item of META_KEYS) {
    document.head.querySelector(item.selector)?.remove();
  }
  setCanonical('');
}

/**
 * 企业官网公开首页：不经过后台登录与侧栏，直接读取已发布版本渲染。
 * 数据源为 GET /home/homepage/published（公开读接口）。
 */
export default function PublicHomepagePage() {
  const [content, setContent] = useState<HomepageContent | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [parseFailed, setParseFailed] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    setParseFailed(false);
    try {
      const response = await fetch('/home/homepage/published', {
        headers: { 'X-Fa-App-Code': 'home' },
      });
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const record = (await response.json()) as PublishedHomepageRecord;
      const raw = record.contentJson || '';
      if (!raw.trim()) {
        setContent(null);
        return;
      }
      try {
        setContent(normalizeHomepageContent(JSON.parse(raw)));
      } catch {
        setContent(null);
        setParseFailed(true);
      }
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : '加载失败');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (content) applyHomepageMeta(content);
    else clearHomepageMeta();
  }, [content]);

  const shellStyle: CSSProperties = {
    minHeight: '100vh',
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 12,
    background: '#f6f8fb',
    color: '#475569',
    fontFamily: '"PingFang SC", "Microsoft YaHei", sans-serif',
    padding: 24,
    textAlign: 'center',
  };

  if (loading) {
    return (
      <div style={{ ...shellStyle, justifyContent: 'center' }}>
        <Spin size="large" tip="正在加载官网内容" />
      </div>
    );
  }

  if (error) {
    return (
      <div style={shellStyle}>
        <div style={{ fontSize: 18, color: '#0f172a', fontWeight: 600 }}>官网内容暂时无法加载</div>
        <div style={{ fontSize: 13 }}>{error}</div>
        <Button type="primary" onClick={() => void load()}>
          重试
        </Button>
      </div>
    );
  }

  if (parseFailed) {
    return (
      <div style={shellStyle}>
        <div style={{ fontSize: 18, color: '#0f172a', fontWeight: 600 }}>官网内容格式异常</div>
        <div style={{ fontSize: 13 }}>内容正在修复中，请稍后重试。</div>
        <div style={{ fontSize: 12, color: '#94a3b8' }}>© 2026 星河科技</div>
        <Button onClick={() => void load()}>重试</Button>
      </div>
    );
  }

  if (!content) {
    return (
      <div style={shellStyle}>
        <div style={{ fontSize: 20, color: '#0f172a', fontWeight: 700 }}>官网正在建设中</div>
        <div style={{ fontSize: 13 }}>内容发布后会在这里展示。</div>
      </div>
    );
  }

  return (
    <div style={{ minHeight: '100vh', background: '#f6f8fb' }}>
      <HomepagePreview content={content} />
    </div>
  );
}
