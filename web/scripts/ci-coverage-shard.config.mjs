import webConfig from '../vite.config.ts'

export default (environment) => {
  const config = webConfig(environment)
  return {
    ...config,
    test: {
      ...config.test,
      fileParallelism: true,
      maxWorkers: 2,
      // The blob carries coverage data. The full configuration reports and enforces it after merging.
      coverage: { ...config.test.coverage, reporter: [], thresholds: undefined },
    },
  }
}
