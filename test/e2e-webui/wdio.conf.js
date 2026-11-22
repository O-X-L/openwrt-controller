// Connects to an already-running Selenium Grid/standalone-Chrome instance
// (started by scripts/dev/test_integration_e2e_webui.sh via Podman, torn down
// by it too) rather than spawning/managing a browser driver itself - no
// `services` entry needed, just point at that instance's own endpoint.
export const config = {
  runner: 'local',
  hostname: process.env.SELENIUM_HOST || 'localhost',
  port: Number(process.env.SELENIUM_PORT || 4444),
  path: '/',

  specs: ['./test/specs/**/*.spec.js'],
  maxInstances: 1,

  capabilities: [
    {
      browserName: 'chrome',
      // The dev stack's API/WebUI listener uses a self-signed dev CA
      // (dev/certs/, see docs_dev/Testing.md) - without this, Chrome's own
      // certificate-error interstitial would block every navigation.
      acceptInsecureCerts: true
    }
  ],

  logLevel: 'warn',
  bail: 0,

  // The embedded WebUI is served same-origin by the controller itself
  // (server/backend/web) - no separate frontend origin/port in this suite.
  baseUrl: process.env.WEBUI_BASE_URL || 'https://localhost:8443',

  waitforTimeout: 10000,
  connectionRetryTimeout: 120000,
  connectionRetryCount: 3,

  framework: 'mocha',
  reporters: ['spec'],
  mochaOpts: {
    ui: 'bdd',
    timeout: 60000
  }
};
