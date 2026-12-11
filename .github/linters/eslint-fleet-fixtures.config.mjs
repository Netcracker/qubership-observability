import common from "./eslint.config.mjs";

export default [
  ...common,
  {
    // The capture tests use these plain-text HTTP responses under their recorded filenames.
    ignores: [
      "fleet-manager/internal/scenario/testdata/capture/api__v1__nodes.json",
      "fleet-manager/internal/scenario/testdata/capture/api__v1__pods.json",
    ],
  },
];
