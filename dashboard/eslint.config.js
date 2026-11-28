// ESLint is the Dashboard's one linter: correctness, React rules, code style
// and the import-path rule. `npm run lint` checks, `npm run lint:fix` fixes.
import js from '@eslint/js'
import stylistic from '@stylistic/eslint-plugin'
import reactHooks from 'eslint-plugin-react-hooks'
import { defineConfig, globalIgnores } from 'eslint/config'
import globals from 'globals'
// typescript-eslint and @eslint-react need TypeScript's classic API, so they
// come from the nested lint-ts project; see lint-ts/index.js.
import { eslintReact, tseslint } from './lint-ts/index.js'

// Inside src, a file in the same directory is imported as ./x and anything
// else through the @/ alias, never with ../ or ./sub/.
const relativeImport = '^\\.\\.?/.*/|^\\.\\./'
const importMessage = 'Inside src, import a file in the same directory as ./x and anything else as @/…'

export default defineConfig([
  // Generated and build output. Vite builds to ../internal/dashboard/dist,
  // which lies outside this lint root. node_modules, lint-ts/node_modules
  // included, is ignored by default.
  globalIgnores([
    'dist/',
    'dist-site/',
    '.astro/',
    'coverage/',
    '.screenshots/',
    '.screenshots-dist/',
    '.wrangler/',
    'test-results/',
    'playwright-report/',
    'public/',
  ]),
  {
    files: ['**/*.{js,mjs,ts,tsx}'],
    extends: [js.configs.recommended, tseslint.configs.recommended],
    languageOptions: {
      globals: { ...globals.browser, ...globals.node },
    },
    plugins: {
      'react-hooks': reactHooks,
      '@eslint-react': eslintReact,
    },
    rules: {
      // The project names deliberately unused values with a leading _.
      '@typescript-eslint/no-unused-vars': ['error', {
        argsIgnorePattern: '^_',
        varsIgnorePattern: '^_',
        destructuredArrayIgnorePattern: '^_',
        ignoreRestSiblings: true,
      }],

      // Extra correctness checks beyond the recommended sets. They and the
      // React checks below warn without failing lint; only rules-of-hooks errs.
      'no-caller': 'warn',
      'no-eval': 'warn',
      'no-iterator': 'warn',
      'no-useless-rename': 'warn',
      '@typescript-eslint/no-unnecessary-parameter-property-assignment': 'warn',
      '@typescript-eslint/no-useless-empty-export': 'warn',

      // React hooks and the React Compiler checks.
      'react-hooks/rules-of-hooks': 'error',
      'react-hooks/exhaustive-deps': 'warn',
      'react-hooks/purity': 'warn',
      'react-hooks/immutability': 'warn',
      'react-hooks/refs': 'warn',
      'react-hooks/globals': 'warn',
      'react-hooks/preserve-manual-memoization': 'warn',
      'react-hooks/set-state-in-effect': 'warn',
      'react-hooks/set-state-in-render': 'warn',
      'react-hooks/static-components': 'warn',
      'react-hooks/use-memo': 'warn',
      'react-hooks/void-use-memo': 'warn',
      'react-hooks/error-boundaries': 'warn',
      'react-hooks/incompatible-library': 'warn',

      // React JSX and class-component checks.
      '@eslint-react/x-no-missing-key': 'warn',
      '@eslint-react/jsx-no-children-prop': 'warn',
      '@eslint-react/dom-no-dangerously-set-innerhtml-with-children': 'warn',
      '@eslint-react/dom-no-void-elements-with-children': 'warn',
      '@eslint-react/x-no-direct-mutation-state': 'warn',
      '@eslint-react/x-no-set-state-in-component-did-mount': 'warn',
      '@eslint-react/x-no-set-state-in-component-did-update': 'warn',
      '@eslint-react/x-no-set-state-in-component-will-update': 'warn',
      '@eslint-react/x-no-unsafe-component-will-mount': 'warn',
      '@eslint-react/x-no-unsafe-component-will-receive-props': 'warn',
      '@eslint-react/x-no-unsafe-component-will-update': 'warn',
      '@eslint-react/dom-no-find-dom-node': 'warn',
      '@eslint-react/dom-no-render-return-value': 'warn',
    },
  },
  {
    // Code style: single quotes, no semicolons, 2-space indent, with the other
    // options matching how the sources are already written.
    files: ['**/*.{js,mjs,ts,tsx}'],
    extends: [stylistic.configs.customize({
      quotes: 'single',
      semi: false,
      indent: 2,
      jsx: true,
      arrowParens: true,
      braceStyle: '1tbs',
    })],
    rules: {
      '@stylistic/quotes': ['error', 'single', { avoidEscape: true, allowTemplateLiterals: 'avoidEscape' }],
      '@stylistic/member-delimiter-style': ['error', {
        multiline: { delimiter: 'none' },
        singleline: { delimiter: 'semi', requireLast: false },
      }],
      '@stylistic/operator-linebreak': ['error', 'after', {
        overrides: { '?': 'before', ':': 'before', '|': 'before', '&': 'before' },
      }],
      '@stylistic/jsx-one-expression-per-line': 'off',
      '@stylistic/generator-star-spacing': ['error', { before: true, after: false }],
      '@stylistic/quote-props': ['error', 'as-needed'],
      '@stylistic/multiline-ternary': 'off',
      '@stylistic/list-style': 'off',
    },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    rules: {
      'no-restricted-imports': ['error', {
        patterns: [{ regex: relativeImport, message: importMessage }],
      }],
      // no-restricted-imports does not see dynamic import().
      'no-restricted-syntax': ['error', {
        selector: `ImportExpression[source.value=/${relativeImport.replaceAll('/', '\\/')}/]`,
        message: importMessage,
      }],
    },
  },
])
