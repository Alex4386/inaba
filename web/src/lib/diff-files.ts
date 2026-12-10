// shortcut: guesses test files from common naming conventions only, upgrade to per-project patterns if a repository names its tests otherwise.
const TEST_PATH = /(^|\/)(tests?|__tests__)\/|_test\.go$|\.test\.[cm]?[jt]sx?$|\.spec\.[^/]+$/;

/** Whether a changed file looks like a test, so the changes panel can leave tests out. */
export function isTestPath(path: string): boolean {
  return TEST_PATH.test(path);
}

/** A changed file too big to draw unasked: thousands of rows, or a line of minified text, hang the page. */
export function isLargeDiff(file: { unifiedLineCount: number; additionLines: string[]; deletionLines: string[] }): boolean {
  return file.unifiedLineCount > 1000 || file.additionLines.some((l) => l.length > 2000) || file.deletionLines.some((l) => l.length > 2000);
}
