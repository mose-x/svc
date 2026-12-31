import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: 'dist',
    rollupOptions: {
      output: {
        // One 1.2 MB chunk made vite warn on every build, which trains readers
        // to ignore the warning -- the exact state in which a real size
        // regression hides. The groups below are the dependency clusters the
        // app actually pulls in; splitting them costs nothing functionally (no
        // dynamic imports exist) and keeps the app chunk to application code.
        manualChunks(id) {
          if (!id.includes('node_modules')) return undefined
          if (id.includes('@ant-design/icons')) return 'antd-icons'
          if (id.includes('rc-') || id.includes('@rc-component'))
            return 'antd-rc'
          if (id.includes('antd')) return 'antd'
          if (
            id.includes('react-dom') ||
            id.includes('/react/') ||
            id.includes('scheduler')
          )
            return 'react'
          if (id.includes('i18next')) return 'i18n'
          return 'vendor'
        },
      },
    },
  },
})
