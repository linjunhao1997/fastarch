import { request } from '@/shared/api/request';
import type {
  HomepageRecord,
  ListHomepageReleasesResponse,
  PublishedHomepageRecord,
} from '@/home/types/homepage';

/**
 * 企业官网控制台的配置接口固定按 home 应用判权：显式下发 X-Fa-App-Code: home，
 * 避免 IAM 控制台选择的管理范围（X-Fa-App-Code）串到 home-service 的功能判权。
 * home 业务数据（首页配置/发布历史）按数据命名空间隔离（ADR-0010）：
 * X-Fa-Namespace-Code 由请求层按左上角数据范围自动下发，服务端 fail-closed。
 */
const HOME_APP_HEADERS = { 'X-Fa-App-Code': 'home' };

export const homeApi = {
  get(): Promise<HomepageRecord> {
    return request<HomepageRecord>('/home/homepage', {
      headers: HOME_APP_HEADERS,
    });
  },

  saveDraft(contentJson: string, expectedVersion: number): Promise<HomepageRecord> {
    return request<HomepageRecord>('/home/homepage/draft', {
      method: 'PUT',
      headers: HOME_APP_HEADERS,
      body: { contentJson, expectedVersion },
    });
  },

  publish(expectedVersion: number): Promise<HomepageRecord> {
    return request<HomepageRecord>('/home/homepage/publish', {
      method: 'POST',
      headers: HOME_APP_HEADERS,
      body: { expectedVersion },
    });
  },

  getPublished(): Promise<PublishedHomepageRecord> {
    return request<PublishedHomepageRecord>('/home/homepage/published', {
      headers: HOME_APP_HEADERS,
    });
  },

  listReleases(pageSize = 20): Promise<ListHomepageReleasesResponse> {
    return request<ListHomepageReleasesResponse>(`/home/homepage/releases?pageSize=${pageSize}`, {
      headers: HOME_APP_HEADERS,
    });
  },

  rollback(version: number, note?: string): Promise<HomepageRecord> {
    return request<HomepageRecord>(`/home/homepage/releases/${version}/rollback`, {
      method: 'POST',
      headers: HOME_APP_HEADERS,
      body: { version, note },
    });
  },
};
