// The lint packages that need TypeScript's classic compiler API.
//
// The Dashboard builds with TypeScript 7, which has no compiler API.
// typescript-eslint supports TypeScript below 6.1 only, and
// @eslint-react/eslint-plugin needs the classic API too. This separate npm
// project gives them their own TypeScript 6, and the root postinstall installs
// it, so the root keeps TypeScript 7 for tsc, Vite and Astro. Remove this
// project once both packages support the root TypeScript.
export { default as tseslint } from 'typescript-eslint'
export { default as eslintReact } from '@eslint-react/eslint-plugin'
