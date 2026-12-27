// Drives the real embedded WebUI (server/backend/web, built from
// server/frontend) in a real browser against the real dev stack
// (dev/docker-compose.yml) - the login/group/device/settings flow an actual
// admin would click through. Unlike test/e2e/ (which onboards a real
// containerized client.agent), no device ever connects in this suite - it's
// testing the UI <-> API integration, not device connectivity (already
// covered separately), so a dispatched task is only ever checked to have
// been *accepted and rendered*, never to reach a terminal status.
//
// `browser`/`$`/`$$`/`expect` are WebdriverIO test-runner globals - no
// import needed (see wdio.conf.js's `framework: 'mocha'`).

// The dev stack's admin login (dev/docker-compose.yml seeds the "admin"
// user's password from OWC_INITIAL_ADMIN_PWD_HASH, whose fixed default is the
// hash of "dev-admin-password").
const ADMIN_USERNAME = process.env.ADMIN_USERNAME || 'admin';
const ADMIN_PASSWORD = process.env.ADMIN_PASSWORD || 'dev-admin-password';

// Svelte 5's `bind:value` on a `<input type="number">` does not reliably pick
// up WebdriverIO's `setValue` (the clear-then-type sequence leaves the field
// at its previous invalid `0`, so the client-side VLAN validation rejects the
// save). Setting the value through the native input setter and dispatching a
// real `input` event is what Svelte's binding actually listens for.
async function setNumberInput(selector, value) {
  await browser.execute(
    (sel, val) => {
      const input = document.querySelector(sel);
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(input, val);
      input.dispatchEvent(new Event('input', { bubbles: true }));
    },
    selector,
    value
  );
}

describe('OpenWRT Controller WebUI', () => {
  it('redirects an unauthenticated visitor to /login', async () => {
    await browser.url('/');
    await browser.waitUntil(async () => (await browser.getUrl()).includes('/login'), {
      timeout: 15000,
      timeoutMsg: 'expected the root page to redirect to /login when logged out'
    });
    await expect($('#username')).toBeDisplayed();
  });

  it('logs in with the seeded admin password', async () => {
    await $('#username').setValue(ADMIN_USERNAME);
    await $('#password').setValue(ADMIN_PASSWORD);
    await $('button=Log in').click();
    await browser.waitUntil(async () => (await browser.getUrl()).includes('/devices'), {
      timeout: 15000,
      timeoutMsg: 'expected a redirect to /devices after a successful login'
    });
  });

  const groupName = `e2e-group-${Date.now()}`;
  const renamedGroup = `${groupName}-renamed`;

  it('creates a group', async () => {
    await browser.url('/groups');
    await $('#name').setValue(groupName);
    await $('button=Create').click();
    await expect($(`a*=${groupName}`)).toBeDisplayed();
  });

  const deviceName = `e2e-device-${Date.now()}`;

  it('creates a device and shows its one-time onboarding command and blob', async () => {
    await browser.url('/devices');
    await $('#name').setValue(deviceName);
    await $('button=Create').click();

    // The add-device dialog shows the copy-paste onboarding command first ...
    const command = $('pre');
    await command.waitForDisplayed({ timeout: 10000 });
    const commandText = await command.getText();
    await expect(commandText).toContain('sh /tmp/setup.sh');

    // ... and the raw base64 config blob behind a collapsible "manual /
    // offline onboarding" section (what docs_dev/Install.md's manual flow
    // pipes into setup.sh).
    await browser.execute(() => {
      document.querySelector('details')?.setAttribute('open', '');
    });
    const blob = $('details pre');
    await blob.waitForDisplayed({ timeout: 10000 });
    const blobText = await blob.getText();
    await expect(blobText).toMatch(/^[A-Za-z0-9+/=]+$/);
    await expect(blobText.length).toBeGreaterThan(200);

    await expect($('button=Copy')).toBeDisplayed();
    await expect($('p*=copy it now')).toBeDisplayed();
    await expect($(`a*=${deviceName}`)).toBeDisplayed();
  });

  it('filters the device list by search and resets', async () => {
    await browser.url('/devices');
    const search = $('input[type="search"]');
    await search.waitForDisplayed({ timeout: 10000 });

    // A matching search keeps the device; a non-matching one empties the
    // table and offers a Reset, which restores the list.
    await search.setValue(deviceName);
    await expect($(`a*=${deviceName}`)).toBeDisplayed();

    await search.setValue('no-such-device-xyz');
    await browser.waitUntil(async () => (await $('p=No devices match the filters.').isDisplayed()), {
      timeout: 10000,
      timeoutMsg: 'expected the non-matching search to empty the device list'
    });
    await expect($('button=Reset')).toBeDisplayed();
    await $('button=Reset').click();
    await expect($(`a*=${deviceName}`)).toBeDisplayed();
  });

  it('shows device detail fields and a collapsed statistics card', async () => {
    await $(`a*=${deviceName}`).click();
    await browser.waitUntil(async () => (await browser.getUrl()).includes('/devices/'), {
      timeout: 10000,
      timeoutMsg: 'expected navigation to the device detail page'
    });

    // The device never reports anything in this suite (no agent connects),
    // so the new detail fields render with their empty placeholders.
    await $('dt=Model').waitForDisplayed({ timeout: 10000 });
    await expect($('dt=Firmware Version')).toBeDisplayed();
    await expect($('dt=Wireless clients')).toBeDisplayed();

    // A device that never connected must be offline *everywhere*: the status
    // badge, the uptime placeholder and the action buttons all derive from the
    // same state and have to agree. Guards the regression where the badge read
    // "Online" while the uptime was "-" and the buttons were greyed out.
    const statusText = await browser.execute(() => {
      const dt = [...document.querySelectorAll('dt')].find((el) => el.textContent.trim() === 'Status');
      return dt?.nextElementSibling?.textContent?.trim() ?? '';
    });
    await expect(statusText).toBe('Offline');

    const uptimeText = await browser.execute(() => {
      const dt = [...document.querySelectorAll('dt')].find((el) => el.textContent.trim() === 'Uptime');
      return dt?.nextElementSibling?.textContent?.trim() ?? '';
    });
    await expect(uptimeText).toBe('-');

    await expect($('button=Reboot')).toBeDisabled();

    // The package-management control. It can't be dispatched here - the
    // device never connects (offline, and no agent version reported), so the
    // agent-upgrade button is disabled, and the packages list is empty.
    await expect($('button=Agent Upgrade')).toBeDisabled();

    // The package list is collapsed by default; expand it to see the empty state.
    await $('#packages-toggle').click();
    await expect($('p=No installed packages reported yet.')).toBeDisplayed();

    // The statistics card starts collapsed; its charts (incl. the new
    // "Uptime" sawtooth) are only rendered after clicking Show. Its toggle has
    // a stable id (#stats-toggle) because the page has another Show/Hide button
    // (the Network card) that would otherwise be matched by `button=Show`.
    await expect($('h3=Uptime')).not.toBeDisplayed();
    await $('#stats-toggle').click();
    await $('h3=Uptime').waitForDisplayed({ timeout: 10000 });
    await $('#stats-toggle').click();
    await expect($('h3=Uptime')).not.toBeDisplayed();
  });

  const renamedDevice = `${deviceName}-renamed`;

  it('renames the device from the device-details page', async () => {
    await browser.url('/devices');
    await $(`a*=${deviceName}`).click();
    await browser.waitUntil(async () => (await browser.getUrl()).includes('/devices/'), {
      timeout: 10000,
      timeoutMsg: 'expected navigation to the device detail page'
    });

    await $('button=Rename Device').click();
    await $('#device-name').waitForDisplayed({ timeout: 10000 });
    await $('#device-name').setValue(renamedDevice);
    await $('#device-name-save').click();

    // The dialog closes and the header title reflects the new name.
    await browser.waitUntil(async () => !(await $('#device-name').isExisting()), {
      timeout: 10000,
      timeoutMsg: 'expected the rename dialog to close after saving'
    });
    await browser.waitUntil(async () => (await browser.getTitle()).includes(renamedDevice), {
      timeout: 10000,
      timeoutMsg: 'expected the page title to reflect the new device name'
    });

    // The device list re-reads the device every second and shows the new name.
    await browser.url('/devices');
    await $(`a*=${renamedDevice}`).waitForDisplayed({ timeout: 10000 });
  });

  it('saves a VLAN with a name and description on the group', async () => {
    await browser.url('/groups');
    await $(`a*=${groupName}`).click();
    await browser.waitUntil(async () => (await browser.getUrl()).includes('/groups/'), {
      timeout: 10000,
      timeoutMsg: 'expected navigation to the group detail page'
    });

    await $('a=Network').click();
    await $('#override').waitForDisplayed({ timeout: 10000 });
    await $('#override').click();
    await $('button=Add VLAN').click();
    await $('input[type="number"]').waitForDisplayed({ timeout: 10000 });

    await setNumberInput('input[type="number"]', '42');
    await $('input[placeholder="e.g. Office"]').setValue('Office');
    await $('input[placeholder="What this network is for"]').setValue('Staff network');
    await $('button=Save').click();

    await browser.waitUntil(async () => (await $('p*=Saved').isDisplayed()), {
      timeout: 10000,
      timeoutMsg: 'expected the VLAN name/description save to be acknowledged'
    });
  });

  it('sets the group Wi-Fi country code and adds an open network', async () => {
    await browser.url('/groups');
    await $(`a*=${groupName}`).click();
    await browser.waitUntil(async () => (await browser.getUrl()).includes('/groups/'), {
      timeout: 10000,
      timeoutMsg: 'expected navigation to the group detail page'
    });

    await $('a=Wireless').click();

    // A fresh stack has no country code anywhere, so the required-country
    // banner shows and blocks Wi-Fi networks.
    await $('strong=No Wi-Fi country code is set.').waitForDisplayed({ timeout: 10000 });

    // Override the (inherited) country code and set DE. The OverrideField's
    // own checkbox has no id, so reach it through the field's label.
    const countryLabel = await $('label[for="country"]');
    const countryOverride = await countryLabel.parentElement().$('input[type="checkbox"]');
    await countryOverride.click();
    await $('#country').waitForDisplayed({ timeout: 10000 });
    await $('#country').setValue('DE');

    // Replace the (inherited, empty) network list with one open SSID.
    await $('label*=Override the list of networks').$('input[type="checkbox"]').click();
    await $('button=Add network').click();
    await $('[id^="ssid-"]').setValue('e2e-wifi');

    // Encryption is a SingleSelect (custom listbox), not a native <select>
    // anymore: open the "Security" dropdown and pick the option by its text.
    await $('button[aria-label="Security"]').click();
    const openEncryption = $('button=Open (no encryption)');
    await openEncryption.waitForDisplayed({ timeout: 10000 });
    await openEncryption.click();

    await $('button=Save').click();
    await browser.waitUntil(async () => (await $('p*=Saved').isDisplayed()), {
      timeout: 10000,
      timeoutMsg: 'expected the wireless settings save to be acknowledged'
    });
  });

  it('renames and deletes the group from the group list', async () => {
    await browser.url('/groups');

    // The rename/delete flows use native `prompt()`/`confirm()`, which
    // headless Chrome auto-dismisses without ever presenting a dialog the
    // WebDriver can interact with ("no such alert"). Stub them in-page so the
    // Svelte handlers get a fixed answer and no native dialog is involved.
    await browser.execute((name) => {
      window.prompt = () => name;
    }, renamedGroup);
    await $('button=Rename').click();
    await expect($(`a*=${renamedGroup}`)).toBeDisplayed();

    await browser.execute(() => {
      window.confirm = () => true;
    });
    await $('button=Delete').click();
    await browser.waitUntil(async () => !(await $(`a*=${renamedGroup}`).isExisting()), {
      timeout: 10000,
      timeoutMsg: 'expected the deleted group to disappear from the group tree'
    });
  });

  it('interacts with the device-list group filter (MultiSelect)', async () => {
    await browser.url('/devices');

    // The MultiSelect trigger is a button whose text is its label ("Group");
    // the options are checkbox labels inside its listbox.
    const groupFilter = $('button*=Group');
    await groupFilter.waitForDisplayed({ timeout: 10000 });
    await groupFilter.click();

    const firstOption = $$('[role="listbox"][aria-label="Group"] label')[0];
    await firstOption.waitForDisplayed({ timeout: 10000 });
    await firstOption.click();

    // Selecting one group updates the trigger's count badge.
    await expect(await groupFilter.getText()).toContain('(1)');
  });

  it('selects the apk-repository mirror and edits the repository URL', async () => {
    await browser.url('/settings/apk-repository');

    // SingleSelect: the trigger carries the field's label as its aria-label,
    // and the options are buttons with role="option".
    const mirror = $('button[aria-label="Repository mirror"]');
    await mirror.waitForDisplayed({ timeout: 10000 });
    await mirror.click();
    const codeberg = $('button=codeberg');
    await codeberg.waitForDisplayed({ timeout: 10000 });
    await codeberg.click();
    await expect(await mirror.getText()).toContain('codeberg');

    const repoUrl = $('#repo-url');
    await repoUrl.setValue('https://repo.example.org:8444');
    await expect(await repoUrl.getValue()).toBe('https://repo.example.org:8444');
  });

  it('creates a user with a role picked from the role dropdown', async () => {
    await browser.url('/settings/users');
    const username = `e2e-user-${Date.now()}`;

    await $('input[placeholder="username"]').setValue(username);
    await $('input[placeholder="password (min 8 chars)"]').setValue('a-secret-password');

    // RoleSelect: the new-user row defaults to read-only; open it and pick
    // read-write (the option is the only "read-write" button while open). The
    // trigger's text is the role plus a "▾" caret (aria-hidden), so match by
    // substring - "button=read-only" would not match "read-only▾".
    await $('button*=read-only').click();
    const readWrite = $('button=read-write');
    await readWrite.waitForDisplayed({ timeout: 10000 });
    await readWrite.click();

    await $('button=Create').click();
    await browser.waitUntil(async () => (await $('p=User created').isDisplayed()), {
      timeout: 10000,
      timeoutMsg: 'expected the user creation notice'
    });
    await expect($(`td=${username}`)).toBeDisplayed();
    await expect($('button*=read-write')).toBeDisplayed();
  });

  it('logs out and returns to the login page', async () => {
    await $('button=Log out').click();
    await browser.waitUntil(async () => (await browser.getUrl()).includes('/login'), {
      timeout: 10000,
      timeoutMsg: 'expected a redirect to /login after logging out'
    });
    await expect($('#username')).toBeDisplayed();
  });
});
