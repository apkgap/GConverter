/**
 * Tailwind theme — Metronic 8/9 (KeenThemes) design system mapped onto `fc.*` semantic tokens
 * so every component and view inherits crisp Metronic Light & Dark surfaces automatically.
 * @type {import('tailwindcss').Config}
 */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  darkMode: 'class',
  theme: {
    extend: {
      fontFamily: {
        sans: ['Inter', 'Segoe UI', 'system-ui', '-apple-system', 'sans-serif'],
      },
      colors: {
        fc: {
          // Metronic semantic surfaces (CSS-variable-backed for Light & Dark modes)
          window: 'rgb(var(--fc-window) / <alpha-value>)',
          background: 'rgb(var(--fc-background) / <alpha-value>)',
          button: 'rgb(var(--fc-button) / <alpha-value>)',
          buttonHover: 'rgb(var(--fc-button-hover) / <alpha-value>)',
          tileHover: 'rgb(var(--fc-tile-hover) / <alpha-value>)',
          controlBorder: 'rgb(var(--fc-border) / <alpha-value>)',
          tileBorder: 'rgb(var(--fc-tile-border) / <alpha-value>)',
          text: 'rgb(var(--fc-text) / <alpha-value>)',
          secondary: 'rgb(var(--fc-secondary) / <alpha-value>)',
          mainLighter: 'rgb(var(--fc-main-lighter) / <alpha-value>)',
          // Metronic Sidebar tokens
          sidebar: '#0D0E12',
          sidebarHover: '#1B1C22',
          sidebarBorder: '#1F212A',
          sidebarText: '#9A9CAE',
          // Metronic Primary Blue (#1B84FF)
          mainLight: '#60A5FA',
          main: '#1B84FF',
          mainDark: '#056EE9',
          mainDarker: '#071437',
          light: '#78829D',
          accent: '#F8285A',
          // Metronic Semantic Status Palette
          pending: '#F6C000',
          pendingBg: '#FFF8DD',
          success: '#17C653',
          successBg: '#DFFFEA',
          error: '#F8285A',
          errorBg: '#FFEEF3',
          warning: '#F6C000',
          warningBg: '#FFF8DD',
          warningText: '#926000',
        },
      },
      boxShadow: {
        'kt-card': '0 3px 4px 0 rgba(0, 0, 0, 0.03)',
        'kt-sm': '0 1px 2px 0 rgba(0, 0, 0, 0.04)',
      },
    },
  },
  plugins: [],
};
