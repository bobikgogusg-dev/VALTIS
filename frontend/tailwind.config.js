/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        valtis: {
          bg: 'rgb(var(--valtis-bg-rgb) / <alpha-value>)',
          surface: 'rgb(var(--valtis-surface-rgb) / <alpha-value>)',
          elevated: '#171C24',
          raised: '#1E2530',
          border: 'rgba(255, 255, 255, 0.08)',
          cyan: 'rgb(var(--valtis-primary-rgb) / <alpha-value>)',
          mint: 'rgb(var(--valtis-secondary-rgb) / <alpha-value>)',
        },
      },
      fontFamily: {
        sans: ['Inter', 'system-ui', '-apple-system', 'Segoe UI', 'sans-serif'],
        mono: ['"JetBrains Mono"', 'ui-monospace', 'SFMono-Regular', 'monospace'],
      },
      transitionTimingFunction: {
        ui: 'cubic-bezier(0.2, 0, 0, 1)',
        spring: 'cubic-bezier(0.175, 0.885, 0.32, 1.275)',
        premium: 'cubic-bezier(0.4, 0, 0.2, 1)',
      },
    },
  },
  plugins: [],
}
