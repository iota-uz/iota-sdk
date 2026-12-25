/** @type {import('tailwindcss').Config} */
// A toast colour reads its --clr-toast-* token and, on a host stylesheet that predates those tokens
// (a consumer's own build of iota.css), the general surface/text/border token, then a literal: an
// undefined token would leave the toast transparent with a currentColor (black) border.
const toastColor = (token, fallback) => `oklch(var(--clr-toast-${token}, ${fallback}))`

module.exports = {
  darkMode: "class",
  theme: {
    extend: {
      // Motion tokens (#1352): `duration-fast ease-out`, never a literal duration on a screen.
      transitionDuration: {
        instant: "var(--motion-instant)",
        fast: "var(--motion-fast)",
        base: "var(--motion-base)",
        slow: "var(--motion-slow)",
      },
      transitionTimingFunction: {
        out: "var(--ease-out)",
        in: "var(--ease-in)",
        standard: "var(--ease-standard)",
      },
      fontFamily: {
        sans: ["Gilroy"]
      },
      backgroundColor: {
        surface: {
          100: "oklch(var(--clr-surface-100))",
          200: "oklch(var(--clr-surface-200))",
          300: "oklch(var(--clr-surface-300))",
          400: "oklch(var(--clr-surface-400))",
          500: "oklch(var(--clr-surface-500))",
          600: "oklch(var(--clr-surface-600))",
        },
        avatar: "oklch(var(--clr-avatar-bg))",
        toast: toastColor("surface", "var(--clr-surface-300, 100% 0 0)"),
        // Status fills (dots, counters) and the off track of a switch: semantic tokens, not palette shades.
        danger: "oklch(var(--clr-border-danger))",
        warning: "oklch(var(--clr-border-warning))",
        track: "oklch(var(--clr-border-strong))",
      },
      borderColor: {
        toast: toastColor("border", "var(--clr-border-subtle, 92.8% 0.006 264.531)"),
        subtle: "oklch(var(--clr-border-subtle) / <alpha-value>)",
        default: "oklch(var(--clr-border-default) / <alpha-value>)",
        strong: "oklch(var(--clr-border-strong) / <alpha-value>)",
        brand: "oklch(var(--clr-border-brand) / <alpha-value>)",
        danger: "oklch(var(--clr-border-danger) / <alpha-value>)",
        warning: "oklch(var(--clr-border-warning) / <alpha-value>)",
        success: "oklch(var(--clr-border-success) / <alpha-value>)",
        disabled: "oklch(var(--clr-border-disabled) / <alpha-value>)",
        // Deprecated compatibility alias. Use border-subtle/default/strong.
        primary: "oklch(var(--clr-border-primary))",
        secondary: "oklch(var(--clr-border-secondary))",
        green: "oklch(var(--clr-border-green))",
        pink: "oklch(var(--clr-border-pink))",
        yellow: "oklch(var(--clr-border-yellow))",
        blue: "oklch(var(--clr-border-blue))",
        purple: "oklch(var(--clr-border-purple))",
      },
      textColor: {
        toast: toastColor("text", "var(--clr-text-100, 18.67% 0 0)"),
        "toast-muted": toastColor("text-muted", "var(--clr-text-200, 44.6% 0.03 256.802)"),
        "toast-icon": toastColor("icon-muted", "var(--clr-text-300, 55.1% 0.027 264.364)"),
        "toast-success": toastColor("success", "var(--clr-text-green, 50% 0.12 168.27)"),
        "toast-error": toastColor("error", "59.16% 0.218 0.58"),
        "toast-warning": toastColor("warning", "var(--clr-text-yellow, 53% 0.13 73.41)"),
        "toast-info": toastColor("info", "var(--clr-text-blue, 52% 0.099 240.98)"),
        // Error text, readable on surfaces in both themes (the danger button's text shade).
        danger: "oklch(var(--clr-danger-btn-text))",
        100: "oklch(var(--clr-text-100))",
        200: "oklch(var(--clr-text-200))",
        300: "oklch(var(--clr-text-300))",
        green: "oklch(var(--clr-text-green))",
        pink: "oklch(var(--clr-text-pink))",
        yellow: "oklch(var(--clr-text-yellow))",
        blue: "oklch(var(--clr-text-blue))",
        purple: "oklch(var(--clr-text-purple))",
        avatar: "oklch(var(--clr-avatar-text))",
      },
      colors: {
        100: "oklch(var(--clr-text-100))",
        200: "oklch(var(--clr-text-200))",
        300: "oklch(var(--clr-text-300))",
        green: "oklch(var(--clr-text-green))",
        pink: "oklch(var(--clr-text-pink))",
        yellow: "oklch(var(--clr-text-yellow))",
        blue: "oklch(var(--clr-text-blue))",
        purple: "oklch(var(--clr-text-purple))",
        avatar: "oklch(var(--clr-avatar-text))",
        black: {
          DEFAULT: "oklch(var(--black))",
          950: "oklch(var(--black-950))",
        },
        primary: {
          DEFAULT: "oklch(var(--primary-500) / <alpha-value>)",
          50: "oklch(var(--primary-50) / <alpha-value>)",
          300: "oklch(var(--primary-300) / <alpha-value>)",
          400: "oklch(var(--primary-400) / <alpha-value>)",
          500: "oklch(var(--primary-500) / <alpha-value>)",
          600: "oklch(var(--primary-600) / <alpha-value>)",
          700: "oklch(var(--primary-700) / <alpha-value>)",
        },
        brand: {
          500: "oklch(var(--primary-500) / <alpha-value>)",
          600: "oklch(var(--primary-600) / <alpha-value>)",
          700: "oklch(var(--primary-700) / <alpha-value>)",
        },
        gray: {
          50: "oklch(var(--gray-50) / <alpha-value>)",
          100: "oklch(var(--gray-100) / <alpha-value>)",
          200: "oklch(var(--gray-200) / <alpha-value>)",
          300: "oklch(var(--gray-300) / <alpha-value>)",
          400: "oklch(var(--gray-400) / <alpha-value>)",
          500: "oklch(var(--gray-500) / <alpha-value>)",
          600: "oklch(var(--gray-600) / <alpha-value>)",
          700: "oklch(var(--gray-700) / <alpha-value>)",
          800: "oklch(var(--gray-800) / <alpha-value>)",
          900: "oklch(var(--gray-900) / <alpha-value>)",
          950: "oklch(var(--gray-950) / <alpha-value>)",
        },
        green: {
          50: "oklch(var(--green-50) / <alpha-value>)",
          100: "oklch(var(--green-100) / <alpha-value>)",
          200: "oklch(var(--green-200) / <alpha-value>)",
          500: "oklch(var(--green-500) / <alpha-value>)",
          600: "oklch(var(--green-600) / <alpha-value>)",
        },
        red: {
          100: "oklch(var(--red-100))",
          200: "oklch(var(--red-200))",
          500: "oklch(var(--red-500) / <alpha-value>)",
          600: "oklch(var(--red-600) / <alpha-value>)",
          700: "oklch(var(--red-700) / <alpha-value>)",
        },
        badge: {
          pink: "oklch(var(--clr-badge-pink))",
          yellow: "oklch(var(--clr-badge-yellow))",
          green: "oklch(var(--clr-badge-green))",
          blue: "oklch(var(--clr-badge-blue))",
          purple: "oklch(var(--clr-badge-purple))",
          gray: "oklch(var(--clr-badge-gray))",
        },
        success: {
          DEFAULT: "oklch(var(--green-500) / <alpha-value>)"
        },
        on: {
          success: "oklch(var(--clr-on-sucess))"
        }
      },
    },
  },
  plugins: [
    // text-toast-action: its fallback follows the host's colour scheme (primary-500 on a dark toast is
    // below 4.5:1), and a browser without light-dark() keeps the plain declaration, token first.
    function ({ addUtilities }) {
      const light = toastColor("action", "var(--primary-500, 58.73% 0.23 279.66)")
      const dark = toastColor("action", "var(--primary-300, 70% 0.15 283.89)")
      addUtilities({
        ".text-toast-action": {
          color: light,
          "@supports (color: light-dark(red, red))": { color: `light-dark(${light}, ${dark})` },
        },
      })
    },
  ],
}
