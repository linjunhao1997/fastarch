import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// vite.config.ts 由 tsconfig.node.json 编译，未引入 @types/node，这里显式声明
// 用到的 process.env（构建脚本通过它注入代理地址）。
declare const process: { env: Record<string, string | undefined> }

// IAM 网关地址：本机 8080 落在 Windows 保留段，IAM 改监听 18081，用 IAM_BASE 覆盖。
const iamBase = process.env.IAM_BASE || 'http://127.0.0.1:8080'

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@': new URL('./src', import.meta.url).pathname,
    },
  },
  server: {
    // Windows 会把 5148-5247 等区段列为「保留端口」(Hyper-V/WSL)，
    // 5173 落在其中会 listen EACCES；固定用保留区之外的 4173。
    host: '127.0.0.1',
    port: 4173,
    strictPort: true,
    // 经 ingress 用 console.fastarch.local 访问时，Vite 的 Host 校验会 403；
    // 放行本机入口域及其子域（前导点表示子域通配）。
    allowedHosts: ['.fastarch.local', 'localhost', '127.0.0.1'],
    proxy: {
      '/authorization/': {
        target: iamBase,
        changeOrigin: true,
      },
      '/account/': {
        target: iamBase,
        changeOrigin: true,
      },
      '/application/': {
        target: iamBase,
        changeOrigin: true,
      },
      '/authentication/': {
        target: iamBase,
        changeOrigin: true,
      },
      '/iam/': {
        target: iamBase,
        changeOrigin: true,
      },
      // sender 服务网关；路由 path /sender/records 与 API 前缀重合，
      // HTML 导航请求（浏览器直访/刷新）必须放行给前端 SPA，只代理 API。
      '/sender/': {
        target: 'http://127.0.0.1:8081',
        changeOrigin: true,
        bypass(req) {
          const accept = req.headers?.accept ?? '';
          const path = (req as { url?: string }).url ?? '';
          // 接受 text/html 且不是明确的 API 路径 → 交给前端路由
          if (typeof accept === 'string' && accept.includes('text/html') && !/\.(json|pb)$/.test(path)) {
            return '/index.html';
          }
          return undefined;
        },
      },
      // flow 服务网关（任务工作台）；/flow/tasks 既是页面路由又是 API 前缀，
      // HTML 导航请求必须放行给前端 SPA，只代理 API 调用。
      '/flow/': {
        target: 'http://127.0.0.1:8082',
        changeOrigin: true,
        bypass(req) {
          const accept = req.headers?.accept ?? '';
          const path = (req as { url?: string }).url ?? '';
          if (typeof accept === 'string' && accept.includes('text/html') && !/\.(json|pb)$/.test(path)) {
            return '/index.html';
          }
          return undefined;
        },
      },
      // home 服务网关（企业官网）；/home/homepage 既是页面路由又是 API 前缀，
      // HTML 导航请求必须放行给前端 SPA，只代理 API 调用。
      '/home/': {
        target: 'http://127.0.0.1:8083',
        changeOrigin: true,
        bypass(req) {
          const accept = req.headers?.accept ?? '';
          const path = (req as { url?: string }).url ?? '';
          if (typeof accept === 'string' && accept.includes('text/html') && !/\.(json|pb)$/.test(path)) {
            return '/index.html';
          }
          return undefined;
        },
      },
      // cd 服务管控面 gateway（容器/K8s 控制台）；/cd/containers 等既是页面路由
      // 又是 API 前缀，HTML 导航请求必须放行给前端 SPA，只代理 API。
      '/cd/': {
        // cd 网关默认 8085；本机端口被系统占用时用 CD_GATEWAY 覆盖。
        target: process.env.CD_GATEWAY || 'http://127.0.0.1:8085',
        changeOrigin: true,
        bypass(req) {
          const accept = req.headers?.accept ?? '';
          const path = (req as { url?: string }).url ?? '';
          if (typeof accept === 'string' && accept.includes('text/html') && !/\.(json|pb)$/.test(path)) {
            return '/index.html';
          }
          return undefined;
        },
      },
    },
  },
  build: {
    rollupOptions: {
      output: {
        manualChunks: {
          'react-vendor': ['react', 'react-dom', 'react-router-dom'],
          'antd': ['antd', '@ant-design/icons'],
          'tanstack': ['@tanstack/react-query'],
        },
      },
    },
  },
})
