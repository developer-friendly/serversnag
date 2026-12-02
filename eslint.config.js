import oxlint from "eslint-plugin-oxlint";
import pluginVue from "eslint-plugin-vue";
import tseslint from "typescript-eslint";

export default [
  ...pluginVue.configs["flat/recommended"],
  { files: ["**/*.vue"], languageOptions: { parserOptions: { parser: tseslint.parser } } },
  { files: ["**/*.ts"], languageOptions: { parser: tseslint.parser } },
  {
    files: ["**/*.vue"],
    rules: {
      "vue/html-self-closing": "off",
      "vue/max-attributes-per-line": "off",
      "vue/singleline-html-element-content-newline": "off",
      "vue/multiline-html-element-content-newline": "off",
      "vue/html-indent": "off",
      "vue/html-closing-bracket-newline": "off",
      "vue/attributes-order": "off",
    },
  },
  {
    files: ["src/**/*.{ts,vue}"],
    ignores: ["src/lib/api.ts"],
    rules: {
      "no-restricted-imports": ["error", { paths: [{ name: "ky", message: "Import { api } from '@/lib/api' instead." }] }],
      "no-restricted-globals": ["error", { name: "fetch", message: "Use api from '@/lib/api'." }],
    },
  },
  ...oxlint.configs["flat/recommended"],
];
