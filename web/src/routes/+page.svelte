<script lang="ts">
  import { onMount } from 'svelte';
  import { SvelteSet } from 'svelte/reactivity';
  import { AppShell, type Destination } from '@tendstead/ui';
  import {
    Download,
    Folder,
    Clock,
    SlidersHorizontal,
    Rss,
    Bell,
    Settings,
    Sun,
    Moon,
    Users,
    RefreshCw,
    X,
    Check,
    Search,
    Music,
    Video,
    Inbox
  } from '@lucide/svelte';
  import '@tendstead/ui/theme.css';
  import '../style.css';
  import { api, attachment, APIError, requestID } from '../lib/api';
  import {
    failureAdviceDE,
    restoreProfile,
    mergeSelection,
    visibleNotifications,
    shareURL,
    blankRecipe,
    blankSubscription,
    emptySnapshot,
    bytes,
    type Snapshot,
    type User,
    type Recipe,
    type RecipePreview,
    type Item,
    type Subscription,
    type File
  } from '../lib/model';
  let lang = $state<'en' | 'de'>('en');
  const t = (en: string, de: string) => (lang === 'de' ? de : en);
  let theme = $state('light'),
    profile = $state(''),
    data = $state<Snapshot>(emptySnapshot()),
    tab = $state('download');
  let initialized = $state(false),
    busy = $state(false),
    error = $state(''),
    notice = $state(''),
    chooser = $state(false),
    newName = $state('');
  let url = $state(''),
    recipeId = $state(''),
    toDevice = $state(false),
    keep = $state(false),
    items = $state<Item[]>([]),
    selected = $state<Record<string, boolean>>({}),
    overrides = $state<Record<string, string>>({}),
    destination = $state(''),
    filename = $state('');
  let discovering = $state(false),
    discoveryId = $state(''),
    playlist = $state(false),
    selectNew = $state(true),
    conflicts = $state<{ url: string; path: string; reason: string }[]>([]);
  let query = $state(''),
    onlyMissing = $state(false),
    editingRecipe = $state<Recipe | null>(null),
    editingSubscription = $state<Subscription | null>(null),
    recipePreview = $state<RecipePreview | null>(null),
    sampleTitle = $state('Artist - Song [Official Video]'),
    sampleArtist = $state('Artist');
  let editingFile = $state<File | null>(null),
    fileArtist = $state(''),
    fileTitle = $state(''),
    fileName = $state(''),
    metadataPreview = $state<Record<string, unknown> | null>(null),
    estimate = $state<{
      recipe: string;
      count: number;
      current_bytes: number;
      estimated_bytes: number;
      unknown_count: number;
      additional_bytes: number;
    } | null>(null);
  let channel = $state('nightly'),
    channelEdited = $state(false),
    levels = $state(['info', 'warn', 'error']);
  let requestGeneration = 0;
  // Only deliver jobs submitted in this tab for the active profile.
  const pendingDownloads = new SvelteSet<string>();
  const notifications = $derived(visibleNotifications(data.notifications, levels));
  const unread = $derived(notifications.filter((n) => !n.read).length);
  const files = $derived(
    data.files.filter(
      (f) =>
        (!onlyMissing || f.status !== 'present') &&
        `${f.title} ${f.artist ?? ''} ${f.path} ${(f.path_history ?? []).join(' ')}`
          .toLowerCase()
          .includes(query.toLowerCase())
    )
  );
  const count = $derived(items.filter((i) => selected[i.id]).length);
  const destinations = $derived<Destination[]>([
    { id: 'download', label: t('Download', 'Herunterladen'), href: '/download', icon: Download },
    {
      id: 'jobs',
      label: t('Jobs', 'Aufträge'),
      href: '/jobs',
      icon: Clock,
      badge:
        data.jobs.filter((j) =>
          ['queued', 'running', 'postprocessing', 'finalizing'].includes(j.state)
        ).length || undefined
    },
    { id: 'library', label: t('Library', 'Mediathek'), href: '/library', icon: Folder },
    {
      id: 'subscriptions',
      label: t('Subscriptions', 'Abonnements'),
      href: '/subscriptions',
      icon: Rss
    },
    {
      id: 'inbox',
      label: t('Inbox', 'Posteingang'),
      href: '/inbox',
      icon: Inbox,
      badge: data.inbox.filter((i) => i.status === 'pending').length || undefined
    },
    { id: 'recipes', label: t('Recipes', 'Rezepte'), href: '/recipes', icon: SlidersHorizontal },
    {
      id: 'notifications',
      label: t('Notifications', 'Mitteilungen'),
      href: '/notifications',
      icon: Bell,
      badge: unread || undefined
    },
    { id: 'settings', label: t('Settings', 'Einstellungen'), href: '/settings', icon: Settings }
  ]);
  const title = $derived(destinations.find((d) => d.id === tab)?.label ?? 'Gather');
  function navigate(event: MouseEvent, d: Destination) {
    event.preventDefault();
    tab = d.id;
    location.hash = d.id;
    error = '';
  }
  async function refresh() {
    const generation = ++requestGeneration,
      requested = profile;
    const next = await api<Snapshot>('/state', requested);
    if (generation !== requestGeneration || requested !== profile) return;
    data = { ...emptySnapshot(), ...next };
    for (const job of data.jobs) {
      if (!pendingDownloads.has(job.id)) continue;
      if (['failed', 'cancelled', 'skipped'].includes(job.state)) {
        pendingDownloads.delete(job.id);
      } else if (job.state === 'completed') {
        pendingDownloads.delete(job.id);
        const link = document.createElement('a');
        link.href = attachment(`/jobs/${job.id}/file`, requested);
        link.download = '';
        link.click();
      }
    }
    levels = next.notification_levels ?? ['info', 'warn', 'error'];
    if (!channelEdited) channel = next.tools.channel;
    if (!data.recipes.some((r) => r.id === recipeId))
      recipeId =
        data.users.find((u) => u.id === profile)?.default_recipe_id ?? data.recipes[0]?.id ?? '';
  }
  async function run(action: () => Promise<void>) {
    if (busy) return;
    busy = true;
    error = '';
    notice = '';
    try {
      await action();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
      if (e instanceof APIError && Array.isArray(e.details.conflicts))
        conflicts = e.details.conflicts as typeof conflicts;
    } finally {
      busy = false;
    }
  }
  async function mutation(path: string, body: unknown = {}, method = 'POST') {
    await api(path, profile, method, body);
    await refresh();
    notice = t('Saved.', 'Gespeichert.');
  }
  async function choose(id: string) {
    pendingDownloads.clear();
    profile = id;
    data = {
      ...emptySnapshot(),
      users: data.users,
      roots: data.roots,
      tools: data.tools,
      files: data.files.filter((file) => !file.temporary)
    };
    recipeId = '';
    localStorage.setItem('gather.profile', id);
    chooser = false;
    discoveryId = '';
    discovering = false;
    query = '';
    conflicts = [];
    items = [];
    selected = {};
    overrides = {};
    editingRecipe = null;
    editingSubscription = null;
    editingFile = null;
    estimate = null;
    await refresh();
  }
  async function createProfile() {
    const user = await api<User>('/users', '', 'POST', { name: newName.trim() });
    newName = '';
    await choose(user.id);
  }
  async function discover() {
    selectNew = true;
    discovering = true;
    items = [];
    selected = {};
    overrides = {};
    conflicts = [];
    try {
      const result = await api<{
        items?: Item[];
        playlist?: boolean;
        discovery_id?: string;
        state?: string;
      }>('/preview', profile, 'POST', { url, recipe_id: recipeId });
      if (result.discovery_id) {
        discoveryId = result.discovery_id;
        await pollDiscovery();
      } else {
        items = result.items ?? [];
        selected = mergeSelection({}, items);
        playlist = !!result.playlist;
        discovering = false;
      }
    } catch (e) {
      discovering = false;
      throw e;
    }
  }
  async function pollDiscovery() {
    if (!discoveryId) return;
    const requestedDiscovery = discoveryId,
      requestedProfile = profile;
    const result = await api<{ items?: Item[]; playlist?: boolean; state: string; error?: string }>(
      `/discoveries/${discoveryId}`,
      profile
    );
    if (requestedDiscovery !== discoveryId || requestedProfile !== profile) return;
    if (result.error || result.state === 'failed') {
      discovering = false;
      discoveryId = '';
      throw new Error(result.error ?? t('Discovery failed.', 'Ermittlung fehlgeschlagen.'));
    }
    if (result.items) {
      items = result.items;
      selected = mergeSelection(selected, items, selectNew);
      playlist = !!result.playlist;
    }
    if (['completed', 'complete', 'ready'].includes(result.state)) {
      discovering = false;
      discoveryId = '';
    }
  }
  async function submit() {
    conflicts = [];
    const chosen = items.filter((i) => selected[i.id]);
    const groups = Map.groupBy(chosen, (i) => overrides[i.id] || recipeId);
    await sendJobs(
      Array.from(groups, ([id, list]) => ({ id, urls: list.map((i) => i.url) })),
      {
        ...(destination ? { destination } : {}),
        ...(filename && chosen.length === 1 ? { filename } : {})
      }
    );
  }
  async function directDownload() {
    items = [];
    conflicts = [];
    await sendJobs([{ id: recipeId, urls: [url] }], {});
  }
  async function sendJobs(
    groups: { id: string; urls: string[] }[],
    options: { destination?: string; filename?: string }
  ) {
    const owner = profile;
    const mode = toDevice ? 'browser' : 'archive';
    const retain = toDevice && keep;
    for (const { id, urls } of groups) {
      const result = await api<{ jobs: { id: string }[]; conflicts?: typeof conflicts }>(
        '/jobs',
        profile,
        'POST',
        {
          urls,
          recipe_id: id,
          mode,
          keep: retain,
          ...options
        },
        requestID()
      );
      if (profile !== owner) return;
      if (result.conflicts?.length) conflicts = result.conflicts;
      if (mode === 'browser' && result.jobs.length === 1) pendingDownloads.add(result.jobs[0].id);
    }
    await refresh();
    tab = 'jobs';
    location.hash = 'jobs';
    notice = t(
      'Selected items submitted. Browser jobs continue if this page closes.',
      'Auswahl eingereicht. Browser-Aufträge laufen weiter, wenn diese Seite geschlossen wird.'
    );
  }
  function editRecipe(recipe?: Recipe) {
    editingRecipe = recipe
      ? structuredClone($state.snapshot(recipe))
      : { ...blankRecipe(), destination: data.roots[0]?.id ?? '' };
    recipePreview = null;
  }
  async function saveRecipe() {
    if (!editingRecipe) return;
    const { id, user_id: _userId, ...body } = editingRecipe;
    await mutation(`/recipes${id ? `/${id}` : ''}`, body, id ? 'PUT' : 'POST');
    editingRecipe = null;
  }
  async function previewRecipe() {
    if (!editingRecipe) return;
    recipePreview = await api('/recipes/preview', profile, 'POST', {
      recipe: editingRecipe,
      item: {
        id: 'preview',
        url: 'https://example.org/media',
        title: sampleTitle,
        artist: sampleArtist,
        uploader: sampleArtist
      }
    });
  }
  function cleanupLabel(rule: string) {
    return rule === 'promotional_suffix'
      ? t('Remove promotional suffix', 'Werbezusatz entfernen')
      : rule === 'matching_artist_prefix'
        ? t('Remove matching artist prefix', 'Passenden Interpreten-Präfix entfernen')
        : t('Normalize whitespace', 'Leerzeichen normalisieren');
  }
  function setCleanupRule(rule: string, checked: boolean) {
    if (!editingRecipe) return;
    editingRecipe.cleanup_rules = editingRecipe.cleanup_rules.filter((value) => value !== rule);
    if (checked) editingRecipe.cleanup_rules.push(rule);
  }
  function isARDSubscription(raw: string): boolean {
    try {
      return ['ardmediathek.de', 'www.ardmediathek.de'].includes(
        new URL(raw).hostname.toLowerCase()
      );
    } catch {
      return false;
    }
  }
  async function saveSubscription() {
    if (!editingSubscription) return;
    const { id, ...body } = editingSubscription;
    if (isARDSubscription(body.url)) body.content = 'videos';
    await mutation(`/subscriptions${id ? `/${id}` : ''}`, body, id ? 'PUT' : 'POST');
    editingSubscription = null;
  }
  async function setLevels(level: string, checked: boolean) {
    const next = checked ? [...levels, level] : levels.filter((l) => l !== level);
    await mutation('/notifications/preferences', { levels: next }, 'PUT');
    levels = next;
  }
  function editFile(file: File) {
    editingFile = file;
    fileArtist = file.artist ?? '';
    fileTitle = file.title;
    fileName = file.filename;
    metadataPreview = null;
  }
  async function redownload(file: File) {
    const ownedRecipe = data.recipes.find((r) => r.id === file.recipe_id);
    if (!ownedRecipe)
      throw new Error(
        t(
          'This shared file cannot be replaced from this profile. Use its source in Download with your own recipe and another destination.',
          'Diese gemeinsame Datei kann aus diesem Profil nicht ersetzt werden. Verwende ihre Quelle unter Herunterladen mit einem eigenen Rezept und anderem Ziel.'
        )
      );
    if (
      confirm(
        t(
          `Replace “${file.title}” only after the new file validates? This downloads its source again.`,
          `„${file.title}“ erst nach Prüfung der neuen Datei ersetzen? Die Quelle wird erneut heruntergeladen.`
        )
      )
    )
      await mutation(`/files/${file.id}/redownload`, { recipe_id: ownedRecipe.id });
  }
  onMount(() => {
    lang = (localStorage.getItem('gather.language') ??
      (navigator.language.startsWith('de') ? 'de' : 'en')) as 'en' | 'de';
    theme =
      localStorage.getItem('gather.theme') ??
      (matchMedia('(prefers-color-scheme:dark)').matches ? 'dark' : 'light');
    document.documentElement.dataset.theme = theme;
    document.documentElement.lang = lang;
    url = shareURL(new URLSearchParams(location.search));
    tab = location.hash.slice(1) || location.pathname.slice(1) || 'download';
    if (!destinations.some((d) => d.id === tab)) tab = 'download';
    let stopped = false;
    (async () => {
      try {
        await refresh();
        const remembered = restoreProfile(localStorage.getItem('gather.profile'), data.users);
        if (remembered) await choose(remembered);
        else chooser = true;
      } catch (e) {
        error = String(e);
      } finally {
        initialized = true;
      }
    })();
    const timer = setInterval(async () => {
      if (stopped || busy) return;
      try {
        if (discoveryId) await pollDiscovery();
        await refresh();
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    }, 3000);
    const hash = () => {
      tab = location.hash.slice(1) || location.pathname.slice(1) || 'download';
      if (!destinations.some((d) => d.id === tab)) tab = 'download';
    };
    window.addEventListener('hashchange', hash);
    return () => {
      stopped = true;
      clearInterval(timer);
      window.removeEventListener('hashchange', hash);
    };
  });
  function toggleTheme() {
    theme = theme === 'dark' ? 'light' : 'dark';
    document.documentElement.dataset.theme = theme;
    localStorage.setItem('gather.theme', theme);
  }
  function changeLanguage() {
    lang = lang === 'en' ? 'de' : 'en';
    localStorage.setItem('gather.language', lang);
    document.documentElement.lang = lang;
  }
</script>

<svelte:head>
  <title>{title} · Gather</title><meta
    name="description"
    content="Gather — your personal media library"
  />
</svelte:head>
<AppShell
  brand="Tendstead"
  appLabel="Gather"
  pageTitle={title}
  pathname={`/${tab}`}
  {destinations}
  mobilePrimaryIds={['download', 'jobs', 'library']}
  onNavigate={navigate}
  labels={{
    menu: t('Menu', 'Menü'),
    allDestinations: t('All destinations', 'Alle Ziele'),
    closeMenu: t('Close menu', 'Menü schließen'),
    skipToContent: t('Skip to content', 'Zum Inhalt'),
    applicationSidebar: t('Application sidebar', 'Seitenleiste'),
    mainNavigation: t('Main navigation', 'Hauptnavigation'),
    mobileNavigation: t('Mobile navigation', 'Mobile Navigation'),
    allNavigation: t('All navigation', 'Gesamte Navigation'),
    connectedServices: t('Connected services', 'Verbundene Dienste'),
    sidebarNote: t('A little more in order.', 'Ein wenig mehr Ordnung.')
  }}
>
  {#snippet pageActions()}
    <button
      class="icon"
      onclick={() => (chooser = true)}
      aria-label={t('Switch profile', 'Profil wechseln')}
      title={data.users.find((u) => u.id === profile)?.name ?? t('Choose profile', 'Profil wählen')}
    >
      <Users size={20} /><span class="desktop-label">
        {data.users.find((u) => u.id === profile)?.name ?? t('Profile', 'Profil')}
      </span>
    </button>
    <button
      class="icon"
      onclick={toggleTheme}
      aria-label={t('Toggle color theme', 'Farbschema wechseln')}
    >
      {#if theme === 'dark'}<Sun size={20} />{:else}<Moon size={20} />{/if}
    </button>
    <button
      class="icon"
      onclick={changeLanguage}
      aria-label={t('Switch to German', 'Zu Englisch wechseln')}
    >
      {lang === 'en' ? 'DE' : 'EN'}
    </button>
  {/snippet}
  {#if error}<div class="alert error" role="alert">
      <span>{error}</span><button
        class="icon"
        onclick={() => (error = '')}
        aria-label={t('Dismiss error', 'Fehler schließen')}
      >
        <X size={18} />
      </button>
    </div>{/if}
  {#if notice}<p class="alert" role="status">{notice}</p>{/if}
  {#if !initialized}<p role="status">{t('Connecting to Gather…', 'Verbindung zu Gather…')}</p>
  {:else if chooser || !profile}
    <section class="card chooser">
      <Users size={30} />
      <h2>{t('Who is gathering?', 'Wer sammelt?')}</h2>
      <p>
        {t(
          'Choose a profile for your recipes, subscriptions and notifications. Profiles do not use passwords.',
          'Wähle ein Profil für Rezepte, Abonnements und Mitteilungen. Profile verwenden keine Passwörter.'
        )}
      </p>
      <div class="stack">
        {#each data.users as user}<button
            onclick={() => run(() => choose(user.id))}
            disabled={busy}
          >
            {user.name}
          </button>{/each}
      </div>
      <form
        onsubmit={(e) => {
          e.preventDefault();
          run(createProfile);
        }}
      >
        <label>
          {t('New profile name', 'Neuer Profilname')}<input
            bind:value={newName}
            required
            maxlength="80"
            autocomplete="name"
          />
        </label><button class="primary" disabled={busy || !newName.trim()}>
          {t('Create profile', 'Profil erstellen')}
        </button>
      </form>
      {#if profile}<button onclick={() => (chooser = false)}>{t('Back', 'Zurück')}</button>{/if}
    </section>
  {:else if tab === 'download'}
    <section class="card">
      <h2>{t('Gather something good', 'Etwas Gutes sammeln')}</h2>
      <p class="muted">
        {t(
          'Download a single link directly or preview a playlist to choose items.',
          'Lade einen einzelnen Titel direkt herunter oder wähle Titel in der Playlist-Vorschau aus.'
        )}
      </p>
      <form
        onsubmit={(e) => {
          e.preventDefault();
          run(e.submitter?.getAttribute('value') === 'direct' ? directDownload : discover);
        }}
      >
        <label>
          {t('Source URL', 'Quell-URL')}<input
            type="url"
            bind:value={url}
            required
            placeholder="https://…"
          />
        </label>
        <div class="grid">
          <label>
            {t('Recipe', 'Rezept')}<select bind:value={recipeId} required>
              {#each data.recipes as r}<option value={r.id}>{r.name}</option>{/each}
            </select>
          </label>
          <div class="download-options">
            <label class="check">
              <input type="checkbox" bind:checked={toDevice} />{t(
                'Download to this device',
                'Auf dieses Gerät herunterladen'
              )}
            </label>
            {#if toDevice}<label class="check">
                <input type="checkbox" bind:checked={keep} />{t(
                  'Also keep in library',
                  'Auch in Mediathek behalten'
                )}
              </label>
            {/if}
          </div>
        </div>
        {#if !toDevice}<p class="muted">
            {t('Saves to the server library.', 'Wird in der Server-Mediathek gespeichert.')}
          </p>
        {:else}
          <p class="muted">
            {t(
              'Prepare on the server, then download to this device. Delivery may need a tap when ready. Temporary files expire after 72 hours.',
              'Auf dem Server vorbereiten, dann auf dieses Gerät herunterladen. Sobald bereit, ist eventuell ein Antippen erforderlich. Temporäre Dateien verfallen nach 72 Stunden.'
            )}
          </p>{/if}
        <div class="row wrap">
          <button type="submit" disabled={busy || discovering || !recipeId}>
            {discovering
              ? t('Discovering…', 'Wird ermittelt…')
              : t('Preview items', 'Einträge ansehen')}
          </button>
          <button
            type="submit"
            value="direct"
            class="primary"
            disabled={busy || discovering || !recipeId}
          >
            <Download size={18} />{t('Direct download', 'Direkt herunterladen')}
          </button>
        </div>
      </form>
    </section>
    {#if items.length}<section class="card">
        <div class="row">
          <h2>{playlist ? t('Playlist review', 'Playlist prüfen') : t('Review', 'Prüfen')}</h2>
          <span>
            {count} / {items.length}
            {t('selected', 'ausgewählt')}{discovering
              ? ` · ${t('still loading', 'wird geladen')}`
              : ''}
          </span>
        </div>
        <div class="row">
          <button
            onclick={() => {
              selectNew = true;
              selected = Object.fromEntries(items.map((i) => [i.id, true]));
            }}
          >
            {t('Select all', 'Alle auswählen')}
          </button><button
            onclick={() => {
              selectNew = false;
              selected = Object.fromEntries(items.map((i) => [i.id, false]));
            }}
          >
            {t('Select none', 'Keine auswählen')}
          </button>
        </div>
        <ul class="media-list">
          {#each items as item (item.id)}<li>
              <label class="check item-check">
                <input
                  type="checkbox"
                  checked={!!selected[item.id]}
                  onchange={(e) => (selected = { ...selected, [item.id]: e.currentTarget.checked })}
                /><span class="sr-only">{item.title}</span>
              </label>
              <div class="thumbnail">
                {#if item.thumbnail}<img
                    src={`/api/thumbnails?url=${encodeURIComponent(item.thumbnail)}`}
                    alt=""
                    loading="lazy"
                    onerror={(e) =>
                      ((e.currentTarget as HTMLImageElement).style.visibility = 'hidden')}
                  />{:else}<Video size={24} />{/if}
              </div>
              <div class="grow">
                <strong>{item.title}</strong>
                <p class="muted">
                  {item.artist ?? item.uploader ?? ''}{item.existing
                    ? ` · ${t('Known output', 'Bekannte Ausgabe')}`
                    : ''}
                </p>
                <label>
                  <span class="sr-only">{t('Recipe for', 'Rezept für')} {item.title}</span><select
                    value={overrides[item.id] || recipeId}
                    onchange={(e) =>
                      (overrides = { ...overrides, [item.id]: e.currentTarget.value })}
                  >
                    {#each data.recipes as r}<option value={r.id}>{r.name}</option>{/each}
                  </select>
                </label>
              </div>
            </li>{/each}
        </ul>
        <details>
          <summary>
            {t('Destination and filename overrides', 'Ziel und Dateinamen überschreiben')}
          </summary><label>
            {t('Destination (named root/subfolder)', 'Ziel (Wurzelname/Unterordner)')}<input
              bind:value={destination}
              placeholder={data.roots[0]?.id ?? 'media'}
            />
          </label><label>
            {t('Filename (one selected item)', 'Dateiname (ein ausgewählter Eintrag)')}<input
              bind:value={filename}
              disabled={count !== 1}
            />
          </label>
        </details>
        <button
          class="primary"
          disabled={busy || !count || discovering}
          onclick={() => run(submit)}
        >
          <Download size={18} />{t('Download selected', 'Auswahl herunterladen')}
        </button>
      </section>{/if}
    {#if conflicts.length}<section class="card alert error">
        <h2>
          {t('Existing files need your decision', 'Vorhandene Dateien erfordern eine Entscheidung')}
        </h2>
        <p>
          {t(
            'Use Preview items to choose another destination, or cancel. Existing files are preserved.',
            'Wähle in der Vorschau ein anderes Ziel oder brich ab. Vorhandene Dateien bleiben erhalten.'
          )}
        </p>
        {#each conflicts as conflict}<p>{conflict.path}: {conflict.reason}</p>{/each}<button
          onclick={() => (conflicts = [])}
        >
          {t('Cancel', 'Abbrechen')}
        </button>
      </section>{/if}
  {:else if tab === 'jobs'}
    <div class="row">
      <p class="muted">
        {t(
          'Server work continues when you leave this page.',
          'Server-Aufträge laufen beim Verlassen dieser Seite weiter.'
        )}
      </p>
      <button
        class="icon"
        aria-label={t('Refresh jobs', 'Aufträge aktualisieren')}
        onclick={() => run(refresh)}
      >
        <RefreshCw size={18} />
      </button>
    </div>
    {#each data.jobs as job (job.id)}<article class="card">
        <div class="row">
          <h2>
            {job.title ||
              (job.state === 'failed'
                ? t('Failed download', 'Fehlgeschlagener Download')
                : job.url)}
          </h2>
          <span class="tag">{job.state}</span>
        </div>
        <progress max="100" value={job.progress} aria-label={t('Job progress', 'Fortschritt')}
        ></progress>
        <p class="muted">
          {Math.round(job.progress)}% · {job.mode === 'browser'
            ? t('Browser download', 'Browser-Download')
            : t('Server library', 'Server-Mediathek')}
        </p>
        {#if job.error}<p class="error-text">
            {t(job.error, failureAdviceDE[job.error_code ?? ''] ?? job.error)}
          </p>
          {#if job.state === 'failed'}<p class="muted">
              {t('Job ID', 'Auftrags-ID')}: <code>{job.id}</code>{#if job.failure_stage}
                · {t('Stage', 'Phase')}: {job.failure_stage}{/if}
            </p>{/if}{/if}
        <div class="row wrap">
          {#if ['queued', 'running', 'postprocessing', 'finalizing'].includes(job.state)}<button
              disabled={busy}
              onclick={() => run(() => mutation(`/jobs/${job.id}/cancel`))}
            >
              {t('Cancel', 'Abbrechen')}
            </button>{/if}{#if ['failed', 'cancelled'].includes(job.state)}<button
              disabled={busy}
              onclick={() => run(() => mutation(`/jobs/${job.id}/retry`))}
            >
              {t('Retry', 'Wiederholen')}
            </button>{/if}{#if job.state === 'completed'}<a
              class="button"
              href={attachment(`/jobs/${job.id}/file`, profile)}
              download
            >
              <Download size={18} />{t('Download file', 'Datei herunterladen')}
            </a>{/if}
        </div>
      </article>{:else}<p class="empty">
        {t(
          'No jobs yet. Preview a link to get started.',
          'Noch keine Aufträge. Beginne mit der Vorschau eines Links.'
        )}
      </p>{/each}
  {:else if tab === 'library'}
    <section class="card">
      <div class="row wrap">
        <label class="grow">
          {t('Search shared library', 'Gemeinsame Mediathek durchsuchen')}<input
            type="search"
            bind:value={query}
          />
        </label><button disabled={busy} onclick={() => run(() => mutation('/library/scan'))}>
          <RefreshCw size={18} />{t('Check presence', 'Dateien prüfen')}
        </button>
      </div>
      <label class="check">
        <input type="checkbox" bind:checked={onlyMissing} />{t(
          'Missing or unavailable only',
          'Nur fehlende oder nicht verfügbare Dateien'
        )}
      </label>
      <p class="muted">
        {t(
          'Missing files stay in history. Redownload is always explicit.',
          'Fehlende Dateien bleiben im Verlauf. Erneutes Herunterladen erfolgt nur ausdrücklich.'
        )}
      </p>
    </section>
    {#each files as file (file.id)}<article class="card">
        <div class="row">
          <h2>{file.title}</h2>
          <span class="tag">{file.status}</span>
        </div>
        <p>{file.artist ?? ''}</p>
        <p class="path muted">{file.path}</p>
        <p class="muted">
          {bytes(file.size)}{file.temporary
            ? ` · ${t('Temporary', 'Temporär')} · ${file.expires_at ?? ''}`
            : ''}
        </p>
        <div class="row wrap">
          {#if file.status === 'present'}<a
              class="button"
              download
              href={attachment(`/files/${file.id}/download`, profile)}
            >
              <Download size={18} />{t('Download', 'Herunterladen')}
            </a><button onclick={() => editFile(file)}>
              {t('Edit metadata / rename', 'Metadaten / Dateiname bearbeiten')}
            </button>{:else}<button
              disabled={busy}
              onclick={() => run(() => mutation(`/files/${file.id}/search`))}
            >
              <Search size={18} />{t('Search for moved file', 'Verschobene Datei suchen')}
            </button>{/if}<button disabled={busy} onclick={() => run(() => redownload(file))}>
            {t('Redownload…', 'Erneut herunterladen…')}
          </button>
        </div>
      </article>{:else}<p class="empty">
        {t('No matching files.', 'Keine passenden Dateien.')}
      </p>{/each}
    {#if editingFile}<section class="card editor">
        <div class="row">
          <h2>{editingFile.title}</h2>
          <button
            class="icon"
            onclick={() => (editingFile = null)}
            aria-label={t('Close editor', 'Editor schließen')}
          >
            <X size={20} />
          </button>
        </div>
        <p class="muted">
          {t(
            'Metadata changes apply to MP3 files. Preview before applying.',
            'Metadaten können bei MP3-Dateien geändert werden. Vor dem Anwenden Vorschau prüfen.'
          )}
        </p>
        <label>
          {t('Artist', 'Interpret')}<input
            bind:value={fileArtist}
            oninput={() => (metadataPreview = null)}
          />
        </label><label>
          {t('Title', 'Titel')}<input
            bind:value={fileTitle}
            oninput={() => (metadataPreview = null)}
          />
        </label><button
          disabled={busy}
          onclick={() =>
            run(async () => {
              metadataPreview = await api(
                `/files/${editingFile!.id}/metadata/preview`,
                profile,
                'POST',
                { artist: fileArtist, title: fileTitle }
              );
            })}
        >
          {t('Preview metadata', 'Metadaten-Vorschau')}
        </button>{#if metadataPreview}<pre>{JSON.stringify(metadataPreview, null, 2)}</pre>
          <button
            disabled={busy}
            onclick={() =>
              run(async () => {
                await mutation(`/files/${editingFile!.id}/metadata`, {
                  artist: fileArtist,
                  title: fileTitle
                });
                editingFile = null;
              })}
          >
            {t('Apply metadata', 'Metadaten anwenden')}
          </button>{/if}
        <hr />
        <label>
          {t('Filename in same directory', 'Dateiname im selben Ordner')}<input
            bind:value={fileName}
          />
        </label><button
          disabled={busy}
          onclick={() =>
            run(async () => {
              await mutation(`/files/${editingFile!.id}/rename`, { filename: fileName });
              editingFile = null;
            })}
        >
          {t('Rename file', 'Datei umbenennen')}
        </button>
      </section>{/if}
  {:else if tab === 'recipes'}
    <div class="row">
      <p class="muted">
        {t(
          'Personal settings for repeatable downloads. Video keeps native maximum quality.',
          'Persönliche Einstellungen für wiederholbare Downloads. Video behält die native Höchstqualität.'
        )}
      </p>
      <button class="primary" onclick={() => editRecipe()}>
        {t('New recipe', 'Neues Rezept')}
      </button>
    </div>
    {#each data.recipes as r}<article class="card">
        <div class="row">
          <h2>{r.name}</h2>
          {#if r.mode === 'audio'}<Music size={22} />{:else}<Video size={22} />{/if}
        </div>
        <p class="muted">
          {r.mode === 'audio'
            ? 'MP3'
            : t('Native maximum-quality video', 'Video in nativer Höchstqualität')} · {r.destination}
        </p>
        <code>{r.filename_template}</code>
        <div class="row wrap">
          <button onclick={() => editRecipe(r)}>{t('Edit', 'Bearbeiten')}</button><button
            disabled={busy}
            onclick={() =>
              run(() => mutation(`/users/${profile}`, { default_recipe_id: r.id }, 'PUT'))}
          >
            {data.users.find((u) => u.id === profile)?.default_recipe_id === r.id
              ? t('Default recipe', 'Standardrezept')
              : t('Make default', 'Als Standard festlegen')}
          </button><button
            disabled={busy}
            onclick={() =>
              run(async () => {
                estimate = {
                  ...(await api<Omit<NonNullable<typeof estimate>, 'recipe'>>(
                    `/recipes/${r.id}/redownload/estimate`,
                    profile,
                    'POST',
                    {}
                  )),
                  recipe: r.id
                };
              })}
          >
            {t('Redownload outputs…', 'Ausgaben neu laden…')}
          </button><button
            disabled={busy}
            onclick={() =>
              run(async () => {
                if (confirm(t('Archive this recipe?', 'Dieses Rezept archivieren?')))
                  await mutation(`/recipes/${r.id}`, undefined, 'DELETE');
              })}
          >
            {t('Archive', 'Archivieren')}
          </button>
        </div>
      </article>{/each}
    {#if editingRecipe}<section class="card editor">
        <div class="row">
          <h2>{t('Recipe editor', 'Rezept bearbeiten')}</h2>
          <button
            class="icon"
            onclick={() => (editingRecipe = null)}
            aria-label={t('Close editor', 'Editor schließen')}
          >
            <X size={20} />
          </button>
        </div>
        <form
          onsubmit={(e) => {
            e.preventDefault();
            run(saveRecipe);
          }}
        >
          <label>{t('Name', 'Name')}<input bind:value={editingRecipe.name} required /></label>
          <div class="grid">
            <label>
              {t('Media type', 'Medientyp')}<select bind:value={editingRecipe.mode}>
                <option value="audio">Music · MP3</option><option value="video">
                  {t('Video · native maximum', 'Video · native Höchstqualität')}
                </option>
              </select>
            </label><label>
              {t('Destination (named root/subfolder)', 'Ziel (Wurzelname/Unterordner)')}<input
                bind:value={editingRecipe.destination}
                required
                list="roots"
              />
            </label>
          </div>
          <datalist id="roots">
            {#each data.roots as root}<option value={root.id}>{root.name}</option>{/each}
          </datalist>
          {#if editingRecipe.mode === 'audio'}<label>
              {t('MP3 quality (0 best, 9 smallest)', 'MP3-Qualität (0 beste, 9 kleinste)')}<input
                type="number"
                min="0"
                max="9"
                bind:value={editingRecipe.audio_quality}
              />
            </label>{/if}<label>
            {t('Filename template', 'Dateinamen-Vorlage')}<input
              bind:value={editingRecipe.filename_template}
              required
            />
          </label>
          <p class="muted">
            {t(
              'Template fields: %(artist)s, %(title)s, %(uploader)s, %(id)s, %(upload_date)s, %(ext)s. Paths stay inside the configured root.',
              'Vorlagenfelder: %(artist)s, %(title)s, %(uploader)s, %(id)s, %(upload_date)s, %(ext)s. Pfade bleiben in der konfigurierten Wurzel.'
            )}
          </p>
          <div class="grid">
            <label>
              {t('Artist template', 'Interpreten-Vorlage')}<input
                bind:value={editingRecipe.artist_template}
              />
            </label><label>
              {t('Title template', 'Titel-Vorlage')}<input
                bind:value={editingRecipe.title_template}
              />
            </label>
          </div>
          <label class="check">
            <input type="checkbox" bind:checked={editingRecipe.embed_thumbnail} />{t(
              'Embed cover image',
              'Cover einbetten'
            )}
          </label><label class="check">
            <input type="checkbox" bind:checked={editingRecipe.embed_metadata} />{t(
              'Embed metadata',
              'Metadaten einbetten'
            )}
          </label>
          <fieldset>
            <legend>
              {t('Ordered title cleanup', 'Geordnete Titelbereinigung')}
            </legend>{#each ['promotional_suffix', 'matching_artist_prefix', 'whitespace'] as rule}<label
                class="check"
              >
                <input
                  type="checkbox"
                  checked={editingRecipe.cleanup_rules.includes(rule)}
                  onchange={(e) => {
                    setCleanupRule(rule, e.currentTarget.checked);
                    recipePreview = null;
                  }}
                />{cleanupLabel(rule)}
              </label>{/each}
            <p class="muted">{editingRecipe.cleanup_rules.map(cleanupLabel).join(' → ')}</p>
          </fieldset>
          <div class="grid">
            <label>
              {t('Preview artist', 'Vorschau-Interpret')}<input bind:value={sampleArtist} />
            </label><label>
              {t('Preview title', 'Vorschau-Titel')}<input bind:value={sampleTitle} />
            </label>
          </div>
          <button type="button" disabled={busy} onclick={() => run(previewRecipe)}>
            {t('Preview cleanup and path', 'Bereinigung und Pfad ansehen')}
          </button>{#if recipePreview}<section
              class="recipe-preview"
              aria-label={t('Recipe preview', 'Rezeptvorschau')}
            >
              <h3>{t('Preview result', 'Vorschauergebnis')}</h3>
              <dl>
                <dt>{t('Artist', 'Interpret')}</dt>
                <dd>{recipePreview.artist}</dd>
                <dt>{t('Title', 'Titel')}</dt>
                <dd>{recipePreview.title}</dd>
                <dt>{t('Filename', 'Dateiname')}</dt>
                <dd class="path">{recipePreview.filename}</dd>
              </dl>
              <h3>{t('Suggested cleanup', 'Vorgeschlagene Bereinigung')}</h3>
              <p class="muted">
                {t(
                  'Choose the rules to save with this recipe. The result above updates to match your selection.',
                  'Wähle die Regeln, die mit diesem Rezept gespeichert werden. Das Ergebnis oben folgt deiner Auswahl.'
                )}
              </p>
              {#each recipePreview.suggestions as suggestion (suggestion.rule)}<div
                  class="cleanup-suggestion"
                >
                  <label class="check">
                    <input
                      type="checkbox"
                      disabled={busy}
                      checked={editingRecipe.cleanup_rules.includes(suggestion.rule)}
                      onchange={(event) => {
                        setCleanupRule(suggestion.rule, event.currentTarget.checked);
                        run(previewRecipe);
                      }}
                    />{t('Apply suggestion', 'Vorschlag anwenden')}: {cleanupLabel(suggestion.rule)}
                  </label>
                  <p><span class="muted">{t('Before', 'Vorher')}: </span>{suggestion.before}</p>
                  <p><span class="muted">{t('After', 'Nachher')}: </span>{suggestion.after}</p>
                </div>{:else}<p class="muted">
                  {t(
                    'No cleanup suggestions for this sample.',
                    'Keine Bereinigungsvorschläge für dieses Beispiel.'
                  )}
                </p>{/each}
            </section>{/if}<button class="primary" disabled={busy}>
            {t('Save recipe', 'Rezept speichern')}
          </button>
        </form>
      </section>{/if}
    {#if estimate}<section class="card alert">
        <h2>{t('Confirm redownload', 'Erneutes Herunterladen bestätigen')}</h2>
        <p>
          {t(
            'Replacements validate before old files are removed. Estimates are not upper bounds.',
            'Ersatzdateien werden geprüft, bevor alte Dateien entfernt werden. Schätzungen sind keine Obergrenzen.'
          )}
        </p>
        <dl>
          <dt>{t('Files', 'Dateien')}</dt>
          <dd>{estimate.count}</dd>
          <dt>{t('Current library size', 'Aktuelle Größe')}</dt>
          <dd>{bytes(estimate.current_bytes)}</dd>
          <dt>{t('Estimated download', 'Geschätzter Download')}</dt>
          <dd>{bytes(estimate.estimated_bytes)}</dd>
          <dt>{t('Additional working space', 'Zusätzlicher Arbeitsbereich')}</dt>
          <dd>{bytes(estimate.additional_bytes)}</dd>
          <dt>{t('Unknown sizes', 'Unbekannte Größen')}</dt>
          <dd>{estimate.unknown_count}</dd>
        </dl>
        <button
          class="primary"
          disabled={busy}
          onclick={() =>
            run(async () => {
              await mutation(`/recipes/${estimate!.recipe}/redownload`, { confirmed: true });
              estimate = null;
            })}
        >
          {t('Confirm and redownload', 'Bestätigen und neu herunterladen')}
        </button><button onclick={() => (estimate = null)}>{t('Cancel', 'Abbrechen')}</button>
      </section>{/if}
  {:else if tab === 'subscriptions'}
    <div class="row">
      <p class="muted">
        {t(
          'Follow sources with your own recipes and schedule.',
          'Quellen mit eigenen Rezepten und Zeitplan verfolgen.'
        )}
      </p>
      <button
        class="primary"
        onclick={() => (editingSubscription = { ...blankSubscription(), recipe_id: recipeId })}
      >
        {t('New subscription', 'Neues Abonnement')}
      </button>
    </div>
    {#each data.subscriptions as s}<article class="card">
        <div class="row">
          <h2>{s.name}</h2>
          <span class="tag">
            {s.paused
              ? t('Paused', 'Pausiert')
              : s.mode === 'review'
                ? t('Review first', 'Zuerst prüfen')
                : t('Automatic', 'Automatisch')}
          </span>
        </div>
        <p class="path muted">{s.url}</p>
        <p>{s.interval} · {s.content}</p>
        {#if s.next_check}<p class="muted">
            {t('Next check', 'Nächste Prüfung')}: {new Date(s.next_check).toLocaleString(lang)}
          </p>{/if}{#if s.error}<p class="error-text">{s.error}</p>{/if}
        <div class="row wrap">
          <button onclick={() => (editingSubscription = structuredClone($state.snapshot(s)))}>
            {t('Edit', 'Bearbeiten')}
          </button><button
            disabled={busy}
            onclick={() =>
              run(() => mutation(`/subscriptions/${s.id}`, { ...s, paused: !s.paused }, 'PUT'))}
          >
            {s.paused ? t('Resume', 'Fortsetzen') : t('Pause', 'Pausieren')}
          </button><button
            disabled={busy || s.paused}
            onclick={() => run(() => mutation(`/subscriptions/${s.id}/check`))}
          >
            {t('Check now', 'Jetzt prüfen')}
          </button><button
            disabled={busy}
            onclick={() =>
              run(async () => {
                if (
                  confirm(
                    t(
                      'Remove subscription? Inbox history is preserved.',
                      'Abonnement entfernen? Der Verlauf bleibt erhalten.'
                    )
                  )
                )
                  await mutation(`/subscriptions/${s.id}`, undefined, 'DELETE');
              })}
          >
            {t('Remove', 'Entfernen')}
          </button>
        </div>
      </article>{:else}<p class="empty">
        {t('No subscriptions yet.', 'Noch keine Abonnements.')}
      </p>{/each}
    {#if editingSubscription}<section class="card editor">
        <div class="row">
          <h2>{t('Subscription editor', 'Abonnement bearbeiten')}</h2>
          <button
            class="icon"
            onclick={() => (editingSubscription = null)}
            aria-label={t('Close editor', 'Editor schließen')}
          >
            <X size={20} />
          </button>
        </div>
        <form
          onsubmit={(e) => {
            e.preventDefault();
            run(saveSubscription);
          }}
        >
          <label>
            {t('Name', 'Name')}<input required bind:value={editingSubscription.name} />
          </label><label>
            {t('Source URL', 'Quell-URL')}<input
              type="url"
              required
              bind:value={editingSubscription.url}
            />
          </label><label>
            {t('Recipe', 'Rezept')}<select bind:value={editingSubscription.recipe_id} required>
              {#each data.recipes as r}<option value={r.id}>{r.name}</option>{/each}
            </select>
          </label>
          <p class="muted">
            {t(
              'YouTube channel or ARD Mediathek season URL. ARD seasons contain videos only.',
              'YouTube-Kanal oder ARD-Mediathek-Staffel-URL. ARD-Staffeln enthalten nur Videos.'
            )}
          </p>
          <div class="grid">
            <label>
              {t('Content', 'Inhalt')}{#if isARDSubscription(editingSubscription.url)}<span>
                  {t('Videos (season)', 'Videos (Staffel)')}
                </span>{:else}<select bind:value={editingSubscription.content}>
                  <option value="both">{t('Videos and Shorts', 'Videos und Shorts')}</option><option
                    value="videos"
                  >
                    Videos
                  </option><option value="shorts">Shorts</option>
                </select>{/if}
            </label><label>
              {t('Schedule', 'Zeitplan')}<select bind:value={editingSubscription.interval}>
                <option value="daily">{t('Daily', 'Täglich')}</option><option value="weekly">
                  {t('Weekly', 'Wöchentlich')}
                </option><option value="monthly">{t('Monthly', 'Monatlich')}</option>
              </select>
            </label>
          </div>
          <label>
            {t('New items', 'Neue Einträge')}<select bind:value={editingSubscription.mode}>
              <option value="review">{t('Review in inbox', 'Im Posteingang prüfen')}</option><option
                value="automatic"
              >
                {t('Download automatically', 'Automatisch herunterladen')}
              </option>
            </select>
          </label><label>
            {t('Initial existing items', 'Bereits vorhandene Einträge')}<select
              bind:value={editingSubscription.initial}
            >
              <option value="future">{t('Future only', 'Nur zukünftige')}</option><option
                value="all"
              >
                {t('All existing', 'Alle vorhandenen')}
              </option><option value="since">{t('Since a date', 'Ab einem Datum')}</option><option
                value="select"
              >
                {t('Select existing in inbox', 'Vorhandene im Posteingang auswählen')}
              </option>
            </select>
          </label>{#if editingSubscription.initial === 'since'}<label>
              {t('Since', 'Seit')}<input
                type="date"
                required
                bind:value={editingSubscription.since}
              />
            </label>{/if}
          <p class="muted">
            {t(
              'Future-only starts after a successful baseline scan. Changing mode does not download pending inbox items.',
              'Nur zukünftige beginnt nach erfolgreicher Basisprüfung. Ein Moduswechsel lädt keine wartenden Posteingangseinträge herunter.'
            )}
          </p>
          <button class="primary" disabled={busy}>
            {t('Save subscription', 'Abonnement speichern')}
          </button>
        </form>
      </section>{/if}
  {:else if tab === 'inbox'}
    <p class="muted">
      {t(
        'Review new items from your subscriptions. Decisions are saved.',
        'Neue Einträge deiner Abonnements prüfen. Entscheidungen werden gespeichert.'
      )}
    </p>
    {#each data.inbox.filter((i) => i.status === 'pending') as item (item.id)}<article class="card">
        <div class="row">
          <div class="thumbnail">
            {#if item.thumbnail}<img
                src={`/api/thumbnails?url=${encodeURIComponent(item.thumbnail)}`}
                alt=""
                loading="lazy"
              />{:else}<Video size={24} />{/if}
          </div>
          <h2 class="grow">{item.title}</h2>
        </div>
        <p class="muted">
          {data.subscriptions.find((s) => s.id === item.subscription_id)?.name ?? ''}
        </p>
        <div class="row">
          <button
            class="primary"
            disabled={busy}
            onclick={() => run(() => mutation(`/inbox/${item.id}/download`))}
          >
            <Download size={18} />{t('Download', 'Herunterladen')}
          </button><button
            disabled={busy}
            onclick={() => run(() => mutation(`/inbox/${item.id}/dismiss`))}
          >
            {t('Dismiss', 'Verwerfen')}
          </button>
        </div>
      </article>{:else}<p class="empty">
        {t('Your inbox is clear.', 'Dein Posteingang ist leer.')}
      </p>{/each}
  {:else if tab === 'notifications'}
    <section class="card">
      <div class="row wrap">
        <h2>{unread} {t('unread', 'ungelesen')}</h2>
        <button
          disabled={busy}
          onclick={() => run(() => mutation('/notifications/read', { all: true }))}
        >
          <Check size={18} />{t('Mark all read', 'Alle als gelesen markieren')}
        </button>
      </div>
      <fieldset class="inline">
        <legend>
          {t('Visible levels', 'Sichtbare Stufen')}
        </legend>{#each ['debug', 'info', 'warn', 'error'] as level}<label class="check">
            <input
              type="checkbox"
              checked={levels.includes(level)}
              onchange={(e) => run(() => setLevels(level, e.currentTarget.checked))}
            />{level}
          </label>{/each}
      </fieldset>
      <p class="muted">
        {t(
          'Hidden levels do not count toward the badge and remain unread.',
          'Ausgeblendete Stufen zählen nicht zum Symbolzähler und bleiben ungelesen.'
        )}
      </p>
    </section>
    {#each notifications as n (n.id)}<article class:unread={!n.read} class="card">
        <div class="row">
          <span class="tag">{n.level}</span><time class="muted">
            {new Date(n.created_at).toLocaleString(lang)}
          </time>
        </div>
        <p>{n.message}</p>
        {#if !n.read}<button
            disabled={busy}
            onclick={() => run(() => mutation('/notifications/read', { ids: [n.id] }))}
          >
            {t('Mark read', 'Als gelesen markieren')}
          </button>{/if}
      </article>{:else}<p class="empty">
        {t('No notifications at these levels.', 'Keine Mitteilungen in diesen Stufen.')}
      </p>{/each}
  {:else if tab === 'settings'}
    <section class="card">
      <h2>{t('Downloader tools', 'Download-Werkzeuge')}</h2>
      <dl>
        <dt>yt-dlp</dt>
        <dd>{data.tools.version || t('Not installed', 'Nicht installiert')}</dd>
        <dt>{t('Last update', 'Letzte Aktualisierung')}</dt>
        <dd>
          {data.tools.last_update ? new Date(data.tools.last_update).toLocaleString(lang) : '—'}
        </dd>
      </dl>
      {#if data.tools.error}<p class="error-text">{data.tools.error}</p>{/if}<label>
        {t('Update channel', 'Update-Kanal')}<select
          bind:value={channel}
          onchange={() => (channelEdited = true)}
        >
          <option value="nightly">Nightly</option><option value="stable">Stable</option>
        </select>
      </label>
      <p class="muted">
        {t(
          'Daily tool updates run independently of downloads. Updates apply to new jobs.',
          'Tägliche Werkzeug-Updates laufen unabhängig von Downloads. Updates gelten für neue Aufträge.'
        )}
      </p>
      <div class="row">
        <button
          disabled={busy || data.tools.updating}
          onclick={() =>
            run(async () => {
              await mutation('/tools/update', { channel });
              channelEdited = false;
            })}
        >
          {data.tools.updating
            ? t('Updating…', 'Wird aktualisiert…')
            : t('Update now', 'Jetzt aktualisieren')}
        </button><button
          disabled={busy || data.tools.updating}
          onclick={() => run(() => mutation('/tools/rollback'))}
        >
          {t('Roll back', 'Zurücksetzen')}
        </button>
      </div>
    </section>
    <section class="card">
      <h2>{t('Storage roots', 'Speicherwurzeln')}</h2>
      <p class="muted">
        {t(
          'Storage paths are configured by the installation administrator.',
          'Speicherpfade werden von der Installationsverwaltung konfiguriert.'
        )}
      </p>
      {#each data.roots as root}<div class="root">
          <strong>{root.name}</strong><code>{root.id}</code><span>
            {root.available
              ? root.writable
                ? t('Available · writable', 'Verfügbar · beschreibbar')
                : t('Available · read only', 'Verfügbar · nur lesbar')
              : t('Unavailable — no writes', 'Nicht verfügbar — keine Schreibzugriffe')}
          </span>{#if root.path}<span class="path muted">{root.path}</span>{/if}
        </div>{/each}
    </section>
    <section class="card">
      <h2>{t('On this device', 'Auf diesem Gerät')}</h2>
      <p>
        {t(
          'Add Gather to your home screen from your browser menu. Share links to Gather when your browser supports Web Share Target. Downloads prepare on the server; background delivery depends on your browser.',
          'Füge Gather über das Browsermenü zum Startbildschirm hinzu. Teile Links mit Gather, wenn dein Browser Web Share Target unterstützt. Downloads werden auf dem Server vorbereitet; die Hintergrundübertragung hängt vom Browser ab.'
        )}
      </p>
      <button onclick={() => (chooser = true)}>{t('Switch profile', 'Profil wechseln')}</button>
    </section>
  {/if}
</AppShell>
