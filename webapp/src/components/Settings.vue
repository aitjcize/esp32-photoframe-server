<template>
  <div class="pa-1 pa-sm-4">
    <!-- On a phone at the bottom, in reach of the thumb, as in the app -->
    <component
      :is="phone ? VBottomNavigation : 'div'"
      v-bind="phone ? { height: 64, class: 'bottom-tabs' } : {}"
    >
      <v-tabs
        v-model="activeMainTab"
        color="primary"
        grow
        :stacked="phone"
        :hide-slider="phone"
        :height="phone ? 64 : undefined"
        class="main-tabs"
        :class="{ 'mb-6': !phone }"
      >
        <v-tab value="frames" prepend-icon="mdi-image-frame">Frames</v-tab>
        <v-tab value="photos" prepend-icon="mdi-image-multiple">Photos</v-tab>
        <v-tab value="pages" prepend-icon="mdi-view-dashboard">Pages</v-tab>
        <v-tab value="create" prepend-icon="mdi-creation">Create</v-tab>
        <v-tab value="settings" prepend-icon="mdi-cog">Settings</v-tab>
      </v-tabs>
    </component>

    <v-window v-model="activeMainTab" :touch="false">
      <v-window-item
        value="frames"
        :transition="false"
        :reverse-transition="false"
      >
        <FrameView
          v-if="openDevice"
          :key="openDevice.id"
          :device="openDevice"
          :waking="wakingDevice === openDevice.id"
          :state="viewState"
          :schedules="viewSchedules"
          v-model:schedule="viewIndex"
          :auto-rotate="!!deviceConfig.auto_rotate"
          :served="viewServed"
          :note="viewNote"
          :photos="viewPhotos"
          :on-page="viewSource === 'page'"
          :can-save="viewReady"
          :saving="savingView"
          @close="closeView"
          @edit="editShown"
          @wake="wake(openDevice)"
          @password="promptFramePassword(openDevice)"
          @retry="readFrame(openDevice)"
          @save="saveView"
          @shown="loadDevices"
        >
          <ScheduleBindingEditor
            v-if="viewed"
            :key="viewed.id"
            chips
            :binding="viewed.binding"
            :load-albums="(src: string) => loadScheduleAlbums(viewed!.id, src)"
            :source-items="deviceSourceItems"
            :source-of="scheduleSourceOf"
            :album-options="scheduleAlbumOptions"
            :ordered-sources="ORDERED_SOURCES"
            :rotation-order-items="ROTATION_ORDERS"
            :frame-ai="frameAi"
            :frame-addresses="deviceAddresses"
            :ai-services="aiServices"
            :panel="framePanel"
            :page-data="pageData"
          />
        </FrameView>
        <FramesTab
          v-else
          :devices="availableDevices"
          :loaded="devicesLoaded"
          :failed="devicesFailed"
          :waking-device="wakingDevice"
          @add="openAddDeviceDialog"
          @retry="loadDevices"
          @open="(device) => (openFrame = device.id)"
          @edit="editDevice"
          @wake="wake"
          @password="promptFramePassword"
          @remove="(device) => removeDevice(device.id)"
        />
      </v-window-item>

      <v-window-item
        value="photos"
        :transition="false"
        :reverse-transition="false"
      >
        <PhotosTab
          v-model="sourceKey"
          :active="activeMainTab === 'photos'"
          @add="showAddConnection = true"
        >
          <!-- Its photos first, what it is set up with (credentials, albums
               or topics, sync) below -->
          <v-card>
            <v-card-text>
              <template v-if="activeConnection || sourceKey === 'gallery'">
                <Gallery>
                  <template #actions>
                    <v-btn
                      variant="tonal"
                      height="40"
                      prepend-icon="mdi-tune"
                      @click="showSourceSettings"
                    >
                      {{
                        activeConnection
                          ? 'Source settings'
                          : 'Albums and Telegram'
                      }}
                    </v-btn>
                  </template>
                </Gallery>
                <v-divider ref="sourceSettings" class="my-6"></v-divider>
              </template>
              <component
                v-if="activeConnection"
                :is="cardComponentFor(activeConnection.source)"
                :key="activeConnection.id"
                ref="activeCard"
                v-bind="activeCardProps"
                :connection="activeConnection"
                :confirm="confirmPrompt"
                :inform="informPrompt"
                :show-message="showMessage"
                @synced="onConnectionSynced"
                @deleted="loadDevices"
              ></component>

              <div
                v-else-if="activeConnectionId !== null"
                class="d-flex justify-center pa-10"
              >
                <v-progress-circular
                  indeterminate
                  color="primary"
                ></v-progress-circular>
              </div>
              <template v-else-if="sourceKey === 'gallery'">
                <v-card-text class="px-0 pb-0">
                  <h3 class="text-subtitle-1 font-weight-bold mb-1">Albums</h3>
                  <div class="text-caption text-grey mb-3">
                    Folders inside the gallery. Select an album above to upload
                    into it, and pick albums per frame in its settings. Photos
                    in no album still belong to the whole gallery.
                  </div>

                  <v-list
                    v-if="galleryStore.albums.length > 0"
                    density="compact"
                    class="border rounded mb-3 py-0"
                  >
                    <v-list-item
                      v-for="album in galleryStore.albums"
                      :key="album.id"
                    >
                      <template #prepend>
                        <v-icon icon="mdi-folder-outline"></v-icon>
                      </template>
                      <v-list-item-title v-if="renamingAlbumId !== album.id">
                        {{ album.name }}
                      </v-list-item-title>
                      <v-text-field
                        v-else
                        v-model="renamingAlbumName"
                        density="compact"
                        variant="outlined"
                        hide-details
                        autofocus
                        class="my-1"
                        style="max-width: 320px"
                        @keyup.enter="saveAlbumName(album)"
                        @keyup.esc="renamingAlbumId = null"
                        @blur="saveAlbumName(album)"
                      ></v-text-field>
                      <v-list-item-subtitle>
                        {{ album.asset_count }} photo{{
                          album.asset_count === 1 ? '' : 's'
                        }}
                      </v-list-item-subtitle>
                      <template #append>
                        <v-btn
                          icon="mdi-pencil"
                          size="x-small"
                          variant="text"
                          title="Rename"
                          @click="startRenameAlbum(album)"
                        ></v-btn>
                        <v-menu>
                          <template #activator="{ props: menu }">
                            <v-btn
                              v-bind="menu"
                              icon="mdi-delete-outline"
                              size="small"
                              variant="text"
                              color="error"
                              title="Delete album"
                            ></v-btn>
                          </template>
                          <v-list density="compact">
                            <v-list-item
                              title="Delete album, keep its photos"
                              subtitle="The photos stay in the gallery, unfiled"
                              @click="deleteGalleryAlbum(album, false)"
                            ></v-list-item>
                            <v-list-item
                              title="Delete album and its photos"
                              base-color="error"
                              @click="deleteGalleryAlbum(album, true)"
                            ></v-list-item>
                          </v-list>
                        </v-menu>
                      </template>
                    </v-list-item>
                  </v-list>

                  <div class="d-flex align-center ga-2 mb-6">
                    <v-text-field
                      v-model="newAlbumName"
                      label="New album"
                      placeholder="e.g. Family, Art"
                      variant="outlined"
                      density="compact"
                      hide-details
                      style="max-width: 320px"
                      @keyup.enter="createGalleryAlbum"
                    ></v-text-field>
                    <v-btn
                      color="primary"
                      variant="tonal"
                      prepend-icon="mdi-plus"
                      :disabled="!newAlbumName.trim()"
                      :loading="creatingAlbum"
                      @click="createGalleryAlbum"
                      >Add</v-btn
                    >
                  </div>

                  <v-divider class="mb-6"></v-divider>

                  <h3 class="text-subtitle-1 font-weight-bold mb-1">
                    Telegram bot (upload)
                  </h3>
                  <div class="text-caption text-grey mb-3">
                    Optional. Configure a Telegram bot to upload photos into the
                    gallery from your phone.
                  </div>

                  <div v-if="store.settings.has_telegram_bot_token">
                    <v-alert
                      type="success"
                      variant="tonal"
                      class="mb-4"
                      density="compact"
                      icon="mdi-check-circle"
                    >
                      Telegram bot configured
                    </v-alert>

                    <v-text-field
                      v-model="telegramAllowedChats"
                      label="Allowed chats"
                      variant="outlined"
                      density="compact"
                      placeholder="e.g. 123456789, -1001234567890"
                      hint="Chat IDs whose photos the bot accepts; any other chat is refused. While empty, the first chat to write to the bot claims it. Send /start to the bot to see a chat's ID."
                      persistent-hint
                      class="mb-2"
                      @change="saveTelegramAllowedChats"
                    ></v-text-field>

                    <v-divider class="my-4"></v-divider>

                    <h3 class="text-subtitle-1 font-weight-bold mb-2">
                      Show new photos
                    </h3>
                    <div class="text-caption text-grey mb-2">
                      Photos sent to the bot can go straight to your frames,
                      too. They are added to the gallery either way.
                    </div>

                    <v-select
                      v-if="galleryStore.albums.length > 0"
                      v-model="form.telegram_album_id"
                      :items="telegramAlbumOptions"
                      item-title="name"
                      item-value="id"
                      label="Upload to album"
                      variant="outlined"
                      density="compact"
                      hint="Photos sent to the bot are filed under this album"
                      persistent-hint
                      class="mb-4"
                      @update:model-value="saveSettingsInternal()"
                    ></v-select>

                    <v-checkbox
                      v-model="form.telegram_push_enabled"
                      label="Show them on frames at once"
                      color="primary"
                      hide-details
                      density="compact"
                      @update:model-value="saveSettingsInternal()"
                    ></v-checkbox>

                    <v-expand-transition>
                      <div v-if="form.telegram_push_enabled" class="mt-2">
                        <v-select
                          v-model="form.telegram_target_device_id"
                          :items="availableDevices"
                          item-title="name"
                          item-value="id"
                          label="Frames to show them on"
                          variant="outlined"
                          density="compact"
                          persistent-hint
                          multiple
                          chips
                          closable-chips
                          @update:model-value="saveSettingsInternal()"
                        ></v-select>
                      </div>
                    </v-expand-transition>

                    <div class="d-flex flex-wrap ga-2 mt-4">
                      <v-btn
                        color="warning"
                        :loading="deletingAllPhotos"
                        @click="deleteAllPhotosForSource('gallery')"
                        >Clear all photos</v-btn
                      >
                      <v-btn
                        color="error"
                        variant="text"
                        @click="disconnectTelegram"
                        >Disconnect</v-btn
                      >
                    </div>
                  </div>

                  <div v-else>
                    <v-text-field
                      v-model="form.telegram_bot_token"
                      label="Telegram bot token"
                      placeholder="Enter bot token"
                      variant="outlined"
                      density="compact"
                      hint="Send photos to your bot to add them to the gallery."
                      persistent-hint
                    ></v-text-field>

                    <v-btn color="primary" class="mt-4" @click="save"
                      >Save token</v-btn
                    >
                  </div>
                </v-card-text>
              </template>
            </v-card-text>
          </v-card>
        </PhotosTab>
      </v-window-item>

      <v-window-item
        value="pages"
        :transition="false"
        :reverse-transition="false"
      >
        <PagesTab
          :active="activeMainTab === 'pages'"
          :devices="availableDevices"
          :confirm="confirmPrompt"
          :inform="informPrompt"
          :ask-password="askFramePassword"
          @open-frame="openRotation"
        />
      </v-window-item>

      <v-window-item
        value="create"
        :transition="false"
        :reverse-transition="false"
      >
        <CreateTab
          v-if="!store.loading"
          :devices="availableDevices"
          @keys="openAiKeys"
        />
      </v-window-item>

      <v-window-item
        value="settings"
        :transition="false"
        :reverse-transition="false"
      >
        <v-card>
          <div
            v-if="store.loading"
            class="d-flex justify-center align-center pa-10"
          >
            <v-progress-circular
              indeterminate
              color="primary"
            ></v-progress-circular>
          </div>

          <div v-else>
            <v-tabs v-model="settingsTab" color="primary" show-arrows>
              <v-tab value="general">General</v-tab>
              <v-tab value="calendar">Calendar</v-tab>
              <v-tab value="security">Security</v-tab>
            </v-tabs>

            <v-window v-model="settingsTab" :touch="false">
              <v-window-item
                value="general"
                :transition="false"
                :reverse-transition="false"
              >
                <v-card-text>
                  <h3 class="text-h6 mb-3">Server</h3>
                  <v-text-field
                    v-model="form.device_image_base_url"
                    label="Server URL for frames"
                    :placeholder="derivedServerBase"
                    persistent-placeholder
                    hint="Base address your photo frames use to reach this server. Leave empty to derive it from your browser's address. Set this for Tailscale, reverse proxies, or custom domains."
                    persistent-hint
                    variant="outlined"
                    density="compact"
                    clearable
                    @update:model-value="saveSettingsInternal()"
                  ></v-text-field>

                  <v-divider class="my-6"></v-divider>

                  <h3 class="text-h6 mb-3">Google</h3>
                  <v-alert
                    type="info"
                    variant="tonal"
                    class="mb-4"
                    density="compact"
                  >
                    <div class="text-body-2">
                      One OAuth client serves every Google Photos and Google
                      Calendar account. Create a project in
                      <a
                        href="https://console.cloud.google.com/"
                        target="_blank"
                        >Google Cloud Console</a
                      >
                      and add the redirect URI:
                      <br />
                      <code
                        >http://[YOUR_SERVER_IP]:8080/api/auth/google/callback</code
                      >
                    </div>
                  </v-alert>

                  <v-text-field
                    v-model="form.google_client_id"
                    label="Client ID"
                    variant="outlined"
                    density="compact"
                    class="mb-2"
                  ></v-text-field>

                  <v-text-field
                    v-model="form.google_client_secret"
                    label="Client secret"
                    type="password"
                    variant="outlined"
                    density="compact"
                    :placeholder="secretPlaceholder('google_client_secret')"
                    :persistent-placeholder="hasSecret('google_client_secret')"
                    :append-inner-icon="
                      hasSecret('google_client_secret')
                        ? 'mdi-delete-outline'
                        : undefined
                    "
                    @click:append-inner="removeSecret('google_client_secret')"
                    class="mb-4"
                  ></v-text-field>

                  <v-btn color="grey-darken-1" @click="save" class="mb-2"
                    >Save credentials</v-btn
                  >

                  <v-divider class="my-6"></v-divider>

                  <h3 class="text-h6 mb-3">Home Assistant</h3>
                  <HomeAssistantForm />

                  <v-divider class="my-6"></v-divider>

                  <h3 ref="aiKeys" class="text-h6 mb-3">AI generation</h3>
                  <p class="text-body-2 mb-4">
                    Optional. With a key, OpenAI or Google Gemini make pictures
                    of what you describe, in the <b>Create</b> tab or for a
                    frame by itself (<b>Frames</b> → edit →
                    <b>AI generation</b>).
                  </p>

                  <v-text-field
                    v-model="form.openai_api_key"
                    label="OpenAI API key"
                    type="password"
                    variant="outlined"
                    density="compact"
                    class="mb-1"
                    hint="sk-..."
                    persistent-hint
                    :placeholder="secretPlaceholder('openai_api_key')"
                    :persistent-placeholder="hasSecret('openai_api_key')"
                    :append-inner-icon="
                      hasSecret('openai_api_key')
                        ? 'mdi-delete-outline'
                        : undefined
                    "
                    @click:append-inner="removeSecret('openai_api_key')"
                  ></v-text-field>
                  <div class="text-caption text-grey ml-2 mb-4">
                    Get your API key at
                    <a
                      href="https://platform.openai.com/api-keys"
                      target="_blank"
                      class="text-primary text-decoration-none"
                      >platform.openai.com</a
                    >
                  </div>

                  <v-text-field
                    v-model="form.google_api_key"
                    label="Google Gemini API key"
                    type="password"
                    variant="outlined"
                    density="compact"
                    class="mb-1"
                    persistent-hint
                    :placeholder="secretPlaceholder('google_api_key')"
                    :persistent-placeholder="hasSecret('google_api_key')"
                    :append-inner-icon="
                      hasSecret('google_api_key')
                        ? 'mdi-delete-outline'
                        : undefined
                    "
                    @click:append-inner="removeSecret('google_api_key')"
                  ></v-text-field>
                  <div class="text-caption text-grey ml-2 mb-4">
                    Get your API key at
                    <a
                      href="https://aistudio.google.com/app/apikey"
                      target="_blank"
                      class="text-primary text-decoration-none"
                      >aistudio.google.com</a
                    >
                  </div>

                  <v-btn color="primary" @click="save">Save API keys</v-btn>
                </v-card-text>
              </v-window-item>
              <!-- The Google accounts whose calendars frames can show -->
              <v-window-item
                value="calendar"
                :transition="false"
                :reverse-transition="false"
              >
                <v-card-text>
                  <div class="text-caption text-grey mb-4">
                    Sign in with the Google accounts whose calendars your frames
                    should show. Each frame picks an account and one of its
                    calendars in its settings (<b>Frames</b> → edit →
                    <b>Calendar events</b>).
                  </div>

                  <v-alert
                    v-if="!googleClientReady"
                    type="warning"
                    variant="tonal"
                    density="compact"
                    class="mb-4"
                  >
                    Enter the Google API client ID and secret under
                    <b>General → Google</b> first.
                    <template #append>
                      <v-btn
                        size="small"
                        variant="text"
                        @click="settingsTab = 'general'"
                        >Open</v-btn
                      >
                    </template>
                  </v-alert>

                  <v-alert
                    v-else-if="
                      connectionsStore.loaded &&
                      calendarConnections.length === 0
                    "
                    type="info"
                    variant="tonal"
                    density="compact"
                    class="mb-4"
                  >
                    No Google account connected for calendars yet.
                  </v-alert>

                  <CalendarConnectionCard
                    v-for="c in calendarConnections"
                    :key="c.id"
                    :connection="c"
                    :confirm="confirmPrompt"
                    :inform="informPrompt"
                    :show-message="showMessage"
                    :before-connect="saveSettingsInternal"
                    :focus="c.id === focusConnectionId"
                    @deleted="loadDevices"
                  ></CalendarConnectionCard>

                  <v-btn
                    color="primary"
                    variant="tonal"
                    prepend-icon="mdi-plus"
                    :disabled="!googleClientReady"
                    @click="showAddCalendar = true"
                  >
                    {{
                      calendarConnections.length
                        ? 'Add another Google account'
                        : 'Add Google account'
                    }}
                  </v-btn>
                </v-card-text>
              </v-window-item>
              <v-window-item
                value="security"
                :transition="false"
                :reverse-transition="false"
              >
                <v-card-text>
                  <SecurityTab :devices="availableDevices" />
                </v-card-text>
              </v-window-item>
            </v-window>
          </div>
        </v-card>
      </v-window-item>
    </v-window>

    <AddConnectionDialog
      v-model="showAddConnection"
      :google-ready="googleClientReady"
      :before-google-connect="saveSettingsInternal"
      @created="onConnectionCreated"
      @open-system="openGoogleSettings"
    ></AddConnectionDialog>
    <AddConnectionDialog
      v-model="showAddCalendar"
      :sources="[CALENDAR_SOURCE]"
      :google-ready="googleClientReady"
      :before-google-connect="saveSettingsInternal"
      @open-system="openGoogleSettings"
    ></AddConnectionDialog>

    <!-- Edit frame dialog (tabbed like the frame's own page) -->
    <v-dialog
      v-model="showEditDeviceDialog"
      max-width="1100px"
      :height="editDialogHeight"
      :fullscreen="smAndDown"
      scrollable
    >
      <v-card>
        <v-card-title>{{
          isAddingDevice ? 'Add frame' : editingDevice.name || 'Edit frame'
        }}</v-card-title>
        <v-tabs
          v-if="!isAddingDevice"
          v-model="deviceDialogTab"
          density="compact"
          show-arrows
          class="flex-shrink-0"
        >
          <v-tab value="general">General</v-tab>
          <v-tab value="network">Network</v-tab>
          <v-tab value="autoRotate">Auto rotate</v-tab>
          <v-tab value="power">Power</v-tab>
          <v-tab value="processing">Image processing</v-tab>
          <v-tab value="ai">AI generation</v-tab>
          <v-tab v-if="!isGrayscale && !dithersOnDevice" value="palette"
            >Palette</v-tab
          >
          <v-tab v-if="isGrayscale" value="grayscale">Grayscale</v-tab>
          <v-tab value="firmware">Firmware</v-tab>
        </v-tabs>
        <v-card-text>
          <v-alert
            v-if="!isAddingDevice && deviceConfigState === 'failed'"
            type="error"
            variant="tonal"
            density="compact"
            class="mb-3"
          >
            <div class="d-flex flex-wrap align-center ga-2">
              <span
                >Couldn't load this frame's settings from the server. What is
                shown below isn't its own, so it can't be saved.</span
              >
              <v-btn size="small" variant="tonal" @click="reloadEditedDevice"
                >Try again</v-btn
              >
            </div>
          </v-alert>
          <!-- A frame on its own hotspot (#90) joins no network, so
                         it can't reach this server: what is saved here waits
                         until it is back on WiFi -->
          <v-alert
            v-if="!isAddingDevice && deviceOnHotspot"
            type="info"
            variant="tonal"
            density="compact"
            class="mb-3"
          >
            This frame runs its own WiFi hotspot and can't reach this server.
            Settings saved here reach it once it is back on a WiFi network.
          </v-alert>
          <!-- The frame refuses the server: say so up front, since
                         nothing saved here reaches it until its password is
                         entered (the field is in the Network tab). -->
          <v-alert
            v-if="!isAddingDevice && editingDevice.auth_required"
            type="warning"
            variant="tonal"
            density="compact"
            class="mb-3"
          >
            <div class="d-flex flex-wrap align-center ga-2">
              <span
                >This frame refuses the password the server has for it, so
                settings saved here reach it only with its next image
                fetch.</span
              >
              <v-btn
                size="small"
                variant="tonal"
                @click="promptForEditingDevice"
                >Enter password</v-btn
              >
            </div>
          </v-alert>
          <!-- Add Device: host, plus a password if the frame needs one -->
          <div v-if="isAddingDevice" class="mt-2">
            <v-text-field
              v-model="editingDevice.host"
              label="Host / IP"
              variant="outlined"
              hint="e.g., photoframe.local or 192.168.1.100"
              persistent-hint
              autofocus
            ></v-text-field>
            <v-checkbox
              v-model="deviceNeedsPassword"
              label="This frame requires a password"
              color="primary"
              density="compact"
              class="mt-2"
              hide-details
            ></v-checkbox>
            <v-text-field
              v-if="deviceNeedsPassword"
              v-model="deviceHttpPassword"
              label="Frame password"
              type="password"
              maxlength="63"
              variant="outlined"
              hint="Set on the frame's own web interface. Without it the frame cannot be read, and placeholder settings are used until you supply it."
              persistent-hint
              class="mt-2"
            ></v-text-field>
          </div>

          <!-- Edit Device: full tabbed UI -->
          <v-tabs-window
            v-if="!isAddingDevice"
            v-model="deviceDialogTab"
            :touch="false"
          >
            <!-- General Tab -->
            <v-tabs-window-item value="general">
              <v-row class="mt-1">
                <v-col cols="12" md="6">
                  <v-text-field
                    v-model="editingDevice.name"
                    label="Frame name"
                    variant="outlined"
                    density="compact"
                    hide-details
                  ></v-text-field>
                </v-col>
              </v-row>
              <v-row>
                <v-col cols="12" md="6">
                  <v-select
                    v-model="deviceConfig.display_orientation"
                    :items="orientationOptions"
                    label="Orientation"
                    variant="outlined"
                    density="compact"
                    hide-details
                  ></v-select>
                </v-col>
                <v-col cols="12" md="6">
                  <v-switch
                    v-model="upsideDown"
                    :disabled="!editingDevice.board_name"
                    label="Upside down"
                    hint="For a frame hung the other way up"
                    persistent-hint
                    color="primary"
                    density="compact"
                  ></v-switch>
                </v-col>
              </v-row>
              <!-- Time zone (#128). The frame stores a POSIX TZ
                             rule and applies it with tzset(), so a zone
                             with DST works; the picker names the rule,
                             the advanced field takes any rule verbatim. -->
              <v-row>
                <v-col cols="12" md="6">
                  <!-- Its extras sit inside the field, as on the
                                 frame's own settings page -->
                  <v-autocomplete
                    v-model="tzZone"
                    :items="tzItems"
                    label="Time zone"
                    variant="outlined"
                    density="compact"
                    auto-select-first
                    :hint="tzHint"
                    persistent-hint
                    @focusin="selectTzSearch"
                  >
                    <template #append-inner>
                      <v-btn
                        icon
                        variant="text"
                        size="x-small"
                        :aria-label="browserZoneLabel"
                        :disabled="
                          browserZoneRule === null ||
                          deviceConfig.timezone === browserZoneRule
                        "
                        @mousedown.stop
                        @keydown.stop
                        @click.stop="useBrowserZone"
                      >
                        <v-icon>mdi-web</v-icon>
                        <v-tooltip activator="parent" location="top">
                          {{ browserZoneLabel }}
                        </v-tooltip>
                      </v-btn>
                      <v-btn
                        icon
                        variant="text"
                        size="x-small"
                        aria-label="Advanced: POSIX TZ rule"
                        :disabled="tzChoice.kind !== 'zone'"
                        @mousedown.stop
                        @keydown.stop
                        @click.stop="tzRuleShown = !tzRuleShown"
                      >
                        <v-icon>mdi-pencil</v-icon>
                        <v-tooltip activator="parent" location="top">
                          Edit the POSIX TZ rule
                        </v-tooltip>
                      </v-btn>
                    </template>
                  </v-autocomplete>
                  <div
                    v-if="tzCaveat !== null"
                    class="text-caption text-warning mt-1"
                  >
                    {{ tzCaveat }}
                  </div>
                  <v-text-field
                    v-if="tzRuleShown"
                    v-model="deviceConfig.timezone"
                    label="POSIX TZ rule"
                    variant="outlined"
                    density="compact"
                    class="mt-3"
                    spellcheck="false"
                    autocapitalize="off"
                    :error-messages="tzProblem ? [tzProblem] : []"
                    hint="Any rule the frame's tzset() takes, e.g. EST5EDT,M3.2.0,M11.1.0. Fixed offsets count hours west: UTC-8 is UTC+8."
                    persistent-hint
                  ></v-text-field>
                </v-col>
              </v-row>
            </v-tabs-window-item>

            <!-- Network Tab: how this server reaches the frame. The
                           frame's own network settings (WiFi, static IP, DNS,
                           NTP) are set on the frame: it ignores them in a
                           server push. -->
            <v-tabs-window-item value="network">
              <v-row class="mt-1">
                <v-col cols="12" md="6">
                  <v-text-field
                    v-model="editingDevice.host"
                    label="Host / IP"
                    variant="outlined"
                    density="compact"
                    hide-details
                  ></v-text-field>
                </v-col>
              </v-row>
              <div class="text-caption text-medium-emphasis mt-2">
                WiFi, static IP, DNS and NTP are set on the frame itself, under
                Settings &gt; Network on
                <a
                  v-if="editingDeviceSavedHost"
                  :href="deviceURL(editingDeviceSavedHost)"
                  target="_blank"
                  rel="noopener"
                  >its web page</a
                ><template v-else>its web page</template>, while it is awake.
              </div>
              <v-row
                v-if="deviceSupportsHaUrl || deviceConfig.status_url !== null"
                class="mt-2"
              >
                <v-col v-if="deviceSupportsHaUrl" cols="12" md="6">
                  <v-text-field
                    v-model="deviceConfig.ha_url"
                    label="Home Assistant URL"
                    placeholder="http://homeassistant.local:8123"
                    maxlength="255"
                    variant="outlined"
                    density="compact"
                    hint="Where the frame reports to Home Assistant. On firmware v2.26.0 or older, save while the frame is awake."
                    persistent-hint
                  ></v-text-field>
                </v-col>
                <v-col v-if="deviceConfig.status_url !== null" cols="12" md="6">
                  <v-text-field
                    v-model="deviceConfig.status_url"
                    label="Status update URL"
                    placeholder="http://server.local:9607/api/frame-status"
                    maxlength="255"
                    :rules="[statusUrlRule]"
                    variant="outlined"
                    density="compact"
                    hint="Where the frame tells that it is online or goes to sleep. This server fills in its own when a schedule starts to use it."
                    persistent-hint
                  ></v-text-field>
                </v-col>
              </v-row>
              <!-- Frame password (#130), where the frame's own web
                             interface keeps it. Two different things: the
                             field records the password the frame already
                             has; the card below changes the frame itself. -->
              <div class="text-subtitle-2 mt-4">Frame password</div>
              <v-row>
                <v-col cols="12" md="6">
                  <v-text-field
                    v-model="deviceHttpPassword"
                    :label="
                      editingDevice.http_password_set && deviceHostMoved
                        ? 'Frame password (enter it again for the new host)'
                        : editingDevice.http_password_set
                          ? 'Frame password (set — blank keeps it)'
                          : 'Frame password (only if enabled on the frame)'
                    "
                    type="password"
                    maxlength="63"
                    variant="outlined"
                    density="compact"
                    hint="The password the frame already has, so this server can reach it. Saving it here does not change the frame."
                    persistent-hint
                  ></v-text-field>
                  <v-btn
                    v-if="editingDevice.http_password_set"
                    size="small"
                    variant="text"
                    color="error"
                    class="mt-1"
                    :disabled="framePasswordBusy"
                    @click="clearDeviceHttpPassword"
                    >Forget password</v-btn
                  >
                </v-col>
              </v-row>
              <!-- Changes the frame itself, unlike the field above,
                             which only tells this server what the frame has. -->
              <v-row>
                <v-col cols="12">
                  <v-card variant="outlined" class="pa-3">
                    <div class="text-subtitle-2">Password protection</div>
                    <div class="text-body-2 text-medium-emphasis">
                      {{
                        editingDevice.http_password_set
                          ? 'Changes the password the frame itself requires.'
                          : 'Makes the frame itself require a password.'
                      }}
                      The server signs in to the frame with the password it has
                      stored, sets the new one on the frame, then stores that
                      too. If the frame does not accept it, nothing changes.
                    </div>
                    <div
                      v-if="framePasswordHostUnsaved"
                      class="text-caption text-warning mt-2"
                    >
                      Save the new Host / IP first: this acts on the frame at
                      the saved address.
                    </div>
                    <div
                      v-if="framePasswordTypedUnsaved"
                      class="text-caption text-warning mt-2"
                    >
                      Save the password typed above first: the server signs in
                      to the frame with the saved one.
                    </div>
                    <div
                      v-if="!framePasswordFormOpen"
                      class="d-flex flex-wrap ga-2 mt-2"
                    >
                      <v-btn
                        size="small"
                        variant="tonal"
                        :disabled="framePasswordBusy || !framePasswordReady"
                        @click="openFramePasswordForm"
                        >{{
                          editingDevice.http_password_set
                            ? 'Change password'
                            : 'Set a password'
                        }}</v-btn
                      >
                      <v-btn
                        v-if="editingDevice.http_password_set"
                        size="small"
                        variant="tonal"
                        color="error"
                        :loading="framePasswordBusy"
                        :disabled="!framePasswordReady"
                        @click="turnOffFramePassword"
                        >Turn off password</v-btn
                      >
                    </div>
                    <div v-else class="mt-2">
                      <v-row dense>
                        <v-col cols="12" md="6">
                          <v-text-field
                            v-model="newFramePassword"
                            label="New frame password"
                            type="password"
                            autocomplete="new-password"
                            variant="outlined"
                            density="compact"
                            hide-details="auto"
                          ></v-text-field>
                        </v-col>
                        <v-col cols="12" md="6">
                          <v-text-field
                            v-model="newFramePasswordRepeat"
                            label="Repeat new frame password"
                            type="password"
                            autocomplete="new-password"
                            variant="outlined"
                            density="compact"
                            hide-details="auto"
                            :error-messages="
                              framePasswordTouched
                                ? framePasswordProblem || []
                                : []
                            "
                          ></v-text-field>
                        </v-col>
                      </v-row>
                      <div class="d-flex flex-wrap ga-2 mt-2">
                        <v-btn
                          size="small"
                          color="primary"
                          :loading="framePasswordBusy"
                          :disabled="!framePasswordReady"
                          @click="applyFramePassword"
                          >Change on the frame</v-btn
                        >
                        <v-btn
                          size="small"
                          variant="text"
                          :disabled="framePasswordBusy"
                          @click="closeFramePasswordForm"
                          >Cancel</v-btn
                        >
                      </div>
                    </div>
                    <v-alert
                      v-if="framePasswordNote"
                      :type="framePasswordNote.type"
                      variant="tonal"
                      density="compact"
                      class="mt-3"
                      >{{ framePasswordNote.text }}</v-alert
                    >
                  </v-card>
                </v-col>
              </v-row>
            </v-tabs-window-item>

            <!-- Auto Rotate Tab -->
            <v-tabs-window-item value="autoRotate">
              <v-switch
                v-model="deviceConfig.auto_rotate"
                label="Auto rotate"
                color="primary"
                hide-details
                class="mt-2 mb-2"
              />
              <!-- Nothing here applies while it is off -->
              <div v-if="deviceConfig.auto_rotate" class="ml-sm-10">
                <v-progress-linear
                  v-if="!scheduleSourcesReady"
                  indeterminate
                  color="primary"
                  class="my-4"
                />
                <RotationSchedule
                  v-else
                  v-model="deviceConfig.rotate_schedules"
                  :sleep="deviceSupportsCron ? null : sleepPreviewWindow"
                  :supports-cron="deviceSupportsCron"
                  :supports-sources="deviceSupportsSchedules"
                  :server-image-url="serverImageUrl"
                  :server-base-url="form.device_image_base_url"
                  :server-urls="serverUrls"
                  :binding-label="scheduleBindingLabel"
                  :binding-ready="scheduleBindingReady"
                >
                  <template #binding="{ binding, scheduleId }">
                    <ScheduleBindingEditor
                      :binding="binding"
                      :load-albums="
                        (src: string) => loadScheduleAlbums(scheduleId, src)
                      "
                      :source-items="deviceSourceItems"
                      :source-of="scheduleSourceOf"
                      :album-options="scheduleAlbumOptions"
                      :ordered-sources="ORDERED_SOURCES"
                      :rotation-order-items="ROTATION_ORDERS"
                      :frame-ai="frameAi"
                      :frame-addresses="deviceAddresses"
                      :ai-services="aiServices"
                      :panel="framePanel"
                      :page-data="pageData"
                    />
                  </template>
                </RotationSchedule>
                <!-- Grouped like the frame's own settings page;
                               a frame with schedules sets them per schedule,
                               in the schedule's dialog -->
                <v-card
                  v-if="!deviceSupportsSchedules && scheduleSourcesReady"
                  variant="outlined"
                  class="mt-4"
                >
                  <v-card-title class="text-subtitle-1">Pictures</v-card-title>
                  <v-card-text class="pt-2">
                    <v-select
                      v-if="!deviceSupportsSchedules"
                      v-model="deviceRotationSource"
                      :items="rotationSourceItems(true)"
                      label="Source"
                      variant="outlined"
                      density="compact"
                      class="mb-2"
                    />

                    <!-- URL source config (shown when rotation mode is URL) -->
                    <div v-if="deviceUsesUrl">
                      <!-- This server: source dropdown -->
                      <v-select
                        v-if="serverSource"
                        v-model="deviceSourceKey"
                        :items="deviceSourceItems"
                        item-title="title"
                        item-value="value"
                        label="Source on this server"
                        variant="outlined"
                        density="compact"
                        hide-details
                        class="mb-2 ml-8"
                        :menu-props="{ maxHeight: 420 }"
                      >
                        <template #selection="{ item }">
                          <span class="text-truncate">{{
                            item.raw.title
                          }}</span>
                          <span
                            v-if="
                              item.raw.group &&
                              item.raw.group !== item.raw.title
                            "
                            class="text-caption text-grey ml-2"
                            >{{ item.raw.group }}</span
                          >
                        </template>
                        <template #item="{ props: itemProps, item }">
                          <v-list-item
                            v-bind="itemProps"
                            :title="item.raw.title"
                            :subtitle="item.raw.subtitle"
                            :prepend-icon="item.raw.icon"
                          >
                            <template v-if="item.raw.notConnected" #append>
                              <v-chip size="x-small" variant="tonal"
                                >Not connected</v-chip
                              >
                            </template>
                          </v-list-item>
                        </template>
                      </v-select>

                      <PageSetup
                        v-if="serverSource && selectedSource === 'page'"
                        v-model:setups="deviceSetups"
                        :page-id="editingDevice.page_id ?? null"
                        :panel="framePanel"
                        :data="{ ...pageData, photos: photosBefore }"
                        class="mt-4 mb-2 ml-8"
                        @update:page-id="(id) => (editingDevice.page_id = id)"
                      />

                      <!-- Per-frame album selection for the chosen source -->
                      <div
                        v-if="serverSource && selectedSource === 'gallery'"
                        class="mb-2 ml-8"
                      >
                        <div class="text-caption text-grey mb-1">
                          Albums for this frame:
                        </div>
                        <AlbumPicker
                          v-model="deviceGalleryAlbumIds"
                          all-label="All gallery photos"
                          :albums="deviceGalleryAlbumOptions"
                          label-field="name"
                          :max-height="220"
                          empty-text="No gallery albums yet. Create them under Photos → Gallery."
                        ></AlbumPicker>
                      </div>

                      <div
                        v-if="
                          serverSource &&
                          selectedSource === 'immich' &&
                          hasConnections('immich')
                        "
                        class="mb-2 ml-8"
                      >
                        <div class="text-caption text-grey mb-1">
                          Albums for this frame:
                        </div>
                        <AlbumPicker
                          v-model="deviceImmichAlbumIds"
                          all-label="All synced Immich photos"
                          :albums="deviceImmichAlbumOptions"
                          label-field="name"
                          :max-height="220"
                          empty-text="No synced Immich albums. Add some in Photos → Immich first."
                        ></AlbumPicker>
                      </div>

                      <div
                        v-if="
                          serverSource &&
                          selectedSource === 'nextcloud_memories' &&
                          hasConnections('nextcloud_memories')
                        "
                        class="mb-2 ml-8"
                      >
                        <div class="text-caption text-grey mb-1">
                          Albums for this frame:
                        </div>
                        <AlbumPicker
                          v-model="deviceNextcloudAlbumIds"
                          all-label="All synced Nextcloud photos"
                          :albums="deviceNextcloudAlbumOptions"
                          label-field="name"
                          :max-height="220"
                          empty-text="No synced Nextcloud albums. Add some in Photos → Nextcloud Memories first."
                        ></AlbumPicker>
                      </div>

                      <div
                        v-if="
                          serverSource &&
                          selectedSource === 'synology_photos' &&
                          hasConnections('synology_photos')
                        "
                        class="mb-2 ml-8"
                      >
                        <div class="text-caption text-grey mb-1">
                          Albums for this frame:
                        </div>
                        <AlbumPicker
                          v-model="deviceSynologyAlbumIds"
                          all-label="All synced Synology photos"
                          :albums="deviceSynologyAlbumOptions"
                          label-field="name"
                          :max-height="220"
                          empty-text="No synced Synology albums. Add some in Photos → Synology first."
                        ></AlbumPicker>
                      </div>

                      <div
                        v-if="serverSource && selectedSource === 'unsplash'"
                        class="mb-2 ml-8"
                      >
                        <div class="text-caption text-grey mb-1">
                          Topics for this frame:
                        </div>
                        <AlbumPicker
                          v-model="deviceUnsplashAlbumIds"
                          all-label="All synced Unsplash photos"
                          :albums="deviceUnsplashAlbumOptions"
                          label-field="name"
                          :max-height="220"
                          empty-text="No synced Unsplash topics. Add some in Photos → Unsplash first."
                        ></AlbumPicker>
                      </div>

                      <div
                        v-if="serverSource && selectedSource === 'pexels'"
                        class="mb-2 ml-8"
                      >
                        <div class="text-caption text-grey mb-1">
                          Topics for this frame:
                        </div>
                        <AlbumPicker
                          v-model="devicePexelsAlbumIds"
                          all-label="All synced Pexels photos"
                          :albums="devicePexelsAlbumOptions"
                          label-field="name"
                          :max-height="220"
                          empty-text="No synced Pexels topics. Add some in Photos → Pexels first."
                        ></AlbumPicker>
                      </div>

                      <v-select
                        v-if="
                          serverSource &&
                          ORDERED_SOURCES.includes(selectedSource)
                        "
                        v-model="editingDevice.rotation_order"
                        :items="ROTATION_ORDERS"
                        label="Order"
                        variant="outlined"
                        density="compact"
                        hide-details
                        class="mb-2 ml-8"
                      ></v-select>
                      <CollageField
                        v-if="
                          serverSource &&
                          ORDERED_SOURCES.includes(selectedSource)
                        "
                        v-model="editingDevice.enable_collage"
                        class="mb-2 ml-8"
                      />

                      <WebAddressFields
                        v-if="serverSource && selectedSource === 'url_proxy'"
                        v-model="deviceAddresses"
                        class="mb-2 ml-8"
                      />
                      <AddWidgets
                        v-if="
                          serverSource &&
                          !['', 'page'].includes(selectedSource) &&
                          !albumsUnread(selectedSource)
                        "
                        :key="`${editingDevice.id} ${deviceSourceKey}`"
                        :setups="deviceSetups"
                        :data="{
                          ...pageData,
                          photos: photosOf(deviceSourceKey),
                        }"
                        class="my-4 ml-8"
                        @use="usePage"
                      />

                      <!-- Custom URL -->
                      <v-text-field
                        v-if="!deviceSupportsSchedules && !useThisServer"
                        v-model="deviceConfig.image_url"
                        label="Image URL"
                        variant="outlined"
                        density="compact"
                        hide-details
                        class="mb-2 ml-8"
                      />

                      <v-checkbox
                        v-if="!deviceSupportsSchedules"
                        v-model="deviceConfig.save_downloaded_images"
                        label="Save downloaded images to Downloads album"
                        color="primary"
                        hide-details
                        class="mb-2"
                      />
                    </div>
                  </v-card-text>
                </v-card>
              </div>

              <!-- Sleep Schedule: legacy quiet-hours, only for
                             pre-cron firmware. Newer firmware expresses the
                             active window in the cron rules instead. -->
              <template v-if="!deviceSupportsCron">
                <v-divider class="my-3" />
                <v-switch
                  v-model="deviceConfig.sleep_schedule_enabled"
                  label="Sleep schedule"
                  color="primary"
                  hide-details
                  class="mb-2"
                />
                <div
                  v-if="deviceConfig.sleep_schedule_enabled"
                  class="ml-sm-10"
                >
                  <v-row dense>
                    <v-col cols="12" sm="6">
                      <v-text-field
                        v-model="deviceConfig.sleep_start_time"
                        label="From"
                        type="time"
                        variant="outlined"
                        density="compact"
                        hide-details
                      />
                    </v-col>
                    <v-col cols="12" sm="6">
                      <v-text-field
                        v-model="deviceConfig.sleep_end_time"
                        label="To"
                        type="time"
                        variant="outlined"
                        density="compact"
                        hide-details
                      />
                    </v-col>
                  </v-row>
                </div>
              </template>

              <template v-if="overlayLeft && !showsOnlyPages">
                <v-divider class="my-4" />
                <div class="text-body-1 font-weight-medium mb-4">
                  Picture style
                </div>
                <v-alert
                  type="info"
                  variant="tonal"
                  density="compact"
                  class="mb-4"
                >
                  This frame still puts {{ overlayLeft }} on its photos. Pages
                  do that now: add them to the photos of a source above instead.
                  <template #append>
                    <v-btn size="small" variant="text" @click="dropOverlay"
                      >Remove</v-btn
                    >
                  </template>
                </v-alert>
                <div
                  v-if="editingDevice.id && editingDevice.width"
                  class="picture-preview"
                >
                  <LayoutPreview
                    :settings="layoutSettings"
                    :collage="!!editingDevice.enable_collage"
                    :frame="editingDevice.id"
                  ></LayoutPreview>
                </div>
              </template>
              <p
                v-else-if="deviceSupportsSchedules && !showsOnlyPages"
                class="text-body-2 text-medium-emphasis mt-4"
              >
                To have the date, the weather or your calendar with the photos,
                open a schedule above and add them there.
              </p>
            </v-tabs-window-item>

            <!-- Power Tab -->
            <v-tabs-window-item value="power">
              <v-switch
                v-model="deviceConfig.deep_sleep_enabled"
                label="Deep sleep"
                color="primary"
                class="mt-2"
                hide-details
              />
              <v-expand-transition>
                <v-alert
                  v-if="!deviceConfig.deep_sleep_enabled"
                  type="warning"
                  variant="tonal"
                  density="compact"
                  class="mt-4"
                >
                  <strong>Power consumption notice</strong><br />
                  Disabling deep sleep keeps the HTTP server accessible but
                  significantly increases power consumption. Only disable if
                  permanently powered via USB.
                </v-alert>
              </v-expand-transition>

              <v-switch
                v-if="deviceSupportsBtWake"
                v-model="deviceConfig.bt_wake_enabled"
                label="Bluetooth wake"
                color="primary"
                class="mt-2"
                hint="Lets the app, this server and Home Assistant wake the frame while it sleeps. A module you added is set up on the frame's own web page. On firmware v2.27.0 or older, save while the frame is awake."
                persistent-hint
              />

              <v-divider class="my-4" />

              <v-switch
                v-model="deviceConfig.low_battery_indicator"
                label="Low battery badge"
                color="primary"
                hint="A small empty-battery icon in the top-right corner of the picture, drawn when the battery is at or below the threshold. Never shown on USB power or while charging."
                persistent-hint
              />
              <v-slider
                v-model="deviceConfig.low_battery_threshold"
                :disabled="!deviceConfig.low_battery_indicator"
                label="Low battery threshold"
                :min="5"
                :max="50"
                :step="5"
                thumb-label="always"
                color="primary"
                class="mt-6"
              >
                <template #thumb-label="{ modelValue }">
                  {{ modelValue }}%
                </template>
              </v-slider>
            </v-tabs-window-item>

            <!-- Processing Tab (matches device webapp ProcessingControls) -->
            <v-tabs-window-item value="processing">
              <ProcessingPreview
                class="sticky-preview"
                :panel="previewPanel"
                :settings="deviceProcessing"
              />
              <v-row class="mt-1">
                <v-col cols="12">
                  <v-card variant="outlined" class="mb-2">
                    <v-card-subtitle class="pt-3"
                      >Processing preset</v-card-subtitle
                    >
                    <v-card-text>
                      <v-btn-toggle
                        v-model="processingPreset"
                        mandatory
                        color="primary"
                        variant="outlined"
                        class="wrap-toggle"
                        @update:model-value="applyProcessingPreset"
                      >
                        <v-btn
                          v-for="p in processingPresetOptions"
                          :key="p.value"
                          :value="p.value"
                        >
                          {{ p.title }}
                        </v-btn>
                      </v-btn-toggle>
                    </v-card-text>
                  </v-card>
                </v-col>
              </v-row>
              <!-- Layout first, matching the device web app -->
              <v-row>
                <v-col cols="12" md="6">
                  <v-select
                    v-model="deviceProcessing.scaleMode"
                    :items="[
                      {
                        title: 'Cover (fill, may crop)',
                        value: 'cover',
                      },
                      {
                        title: 'Fit (show entire photo)',
                        value: 'fit',
                      },
                    ]"
                    label="Scale mode"
                    variant="outlined"
                    density="compact"
                  ></v-select>
                </v-col>
                <v-col
                  v-if="deviceProcessing.scaleMode === 'fit'"
                  cols="12"
                  md="6"
                >
                  <v-select
                    v-model="deviceProcessing.backgroundColor"
                    :items="[
                      { title: 'White', value: 'white' },
                      { title: 'Black', value: 'black' },
                    ]"
                    label="Background"
                    variant="outlined"
                    density="compact"
                  ></v-select>
                </v-col>
              </v-row>
              <v-row v-if="!dithersOnDevice">
                <v-col cols="12" md="6">
                  <v-select
                    v-model="deviceProcessing.ditherAlgorithm"
                    :items="ditherOptions"
                    item-title="title"
                    item-value="value"
                    label="Dithering algorithm"
                    variant="outlined"
                    density="compact"
                  />
                </v-col>
                <v-col cols="12" md="6">
                  <v-select
                    v-model="deviceProcessing.colorMethod"
                    :items="[
                      { title: 'RGB', value: 'rgb' },
                      { title: 'LAB', value: 'lab' },
                    ]"
                    label="Color matching"
                    variant="outlined"
                    density="compact"
                  />
                </v-col>
              </v-row>

              <v-row>
                <v-col cols="12" md="6">
                  <v-slider
                    v-model="deviceProcessing.exposure"
                    :min="0.5"
                    :max="2.0"
                    :step="0.01"
                    label="Exposure"
                    thumb-label
                    color="primary"
                    class="proc-slider"
                  >
                    <template #append>
                      <span class="text-body-2">{{
                        deviceProcessing.exposure.toFixed(2)
                      }}</span>
                    </template>
                  </v-slider>
                </v-col>
                <v-col v-if="!isGrayscale" cols="12" md="6">
                  <v-slider
                    v-model="deviceProcessing.saturation"
                    :min="0.5"
                    :max="2.0"
                    :step="0.01"
                    label="Saturation"
                    thumb-label
                    color="primary"
                    class="proc-slider"
                  >
                    <template #append>
                      <span class="text-body-2">{{
                        deviceProcessing.saturation.toFixed(2)
                      }}</span>
                    </template>
                  </v-slider>
                </v-col>
                <v-col v-if="!dithersOnDevice" cols="12" md="6">
                  <v-checkbox
                    v-model="deviceProcessing.compressDynamicRange"
                    label="Compress dynamic range"
                    hint="Map brightness to display's actual white point"
                    persistent-hint
                    color="primary"
                    density="compact"
                  />
                </v-col>
              </v-row>

              <v-row>
                <v-col cols="12" md="6">
                  <v-select
                    v-model="deviceProcessing.toneMode"
                    :items="[
                      { title: 'Contrast', value: 'contrast' },
                      { title: 'S-curve', value: 'scurve' },
                    ]"
                    label="Tone mapping"
                    variant="outlined"
                    density="compact"
                  />
                </v-col>
                <v-col
                  v-if="deviceProcessing.toneMode !== 'scurve'"
                  cols="12"
                  md="6"
                >
                  <v-slider
                    v-model="deviceProcessing.contrast"
                    :min="0.5"
                    :max="2.0"
                    :step="0.01"
                    label="Contrast"
                    thumb-label
                    color="primary"
                    class="proc-slider"
                  >
                    <template #append>
                      <span class="text-body-2">{{
                        deviceProcessing.contrast.toFixed(2)
                      }}</span>
                    </template>
                  </v-slider>
                </v-col>
              </v-row>

              <v-expand-transition>
                <v-card
                  v-if="deviceProcessing.toneMode === 'scurve'"
                  variant="tonal"
                  class="mt-2"
                >
                  <v-card-subtitle class="pt-3"
                    >S-curve parameters</v-card-subtitle
                  >
                  <v-card-text>
                    <v-row>
                      <v-col cols="12" md="6">
                        <v-slider
                          v-model="deviceProcessing.strength"
                          :min="0"
                          :max="1"
                          :step="0.01"
                          label="Strength"
                          thumb-label
                          color="primary"
                        >
                          <template #append
                            ><span class="text-body-2">{{
                              deviceProcessing.strength.toFixed(2)
                            }}</span></template
                          >
                        </v-slider>
                      </v-col>
                      <v-col cols="12" md="6">
                        <v-slider
                          v-model="deviceProcessing.shadowBoost"
                          :min="-1"
                          :max="1"
                          :step="0.01"
                          label="Shadow boost"
                          thumb-label
                          color="primary"
                        >
                          <template #append
                            ><span class="text-body-2">{{
                              deviceProcessing.shadowBoost.toFixed(2)
                            }}</span></template
                          >
                        </v-slider>
                      </v-col>
                      <v-col cols="12" md="6">
                        <v-slider
                          v-model="deviceProcessing.highlightCompress"
                          :min="0.5"
                          :max="5"
                          :step="0.01"
                          label="Highlight compress"
                          thumb-label
                          color="primary"
                        >
                          <template #append
                            ><span class="text-body-2">{{
                              deviceProcessing.highlightCompress.toFixed(2)
                            }}</span></template
                          >
                        </v-slider>
                      </v-col>
                      <v-col cols="12" md="6">
                        <v-slider
                          v-model="deviceProcessing.midpoint"
                          :min="0.3"
                          :max="0.7"
                          :step="0.01"
                          label="Midpoint"
                          thumb-label
                          color="primary"
                        >
                          <template #append
                            ><span class="text-body-2">{{
                              deviceProcessing.midpoint.toFixed(2)
                            }}</span></template
                          >
                        </v-slider>
                      </v-col>
                    </v-row>
                  </v-card-text>
                </v-card>
              </v-expand-transition>
            </v-tabs-window-item>

            <!-- AI Generation Tab -->
            <v-tabs-window-item value="ai">
              <v-alert
                type="info"
                variant="tonal"
                density="compact"
                class="mt-2 mb-4"
              >
                API keys are stored on the frame for client-side AI image
                generation. Server-side AI provider/model/prompt are used when
                the image source is set to AI generation.
              </v-alert>

              <v-text-field
                v-model="deviceConfig.openai_api_key"
                label="OpenAI API key"
                variant="outlined"
                density="compact"
                type="password"
                placeholder="sk-..."
                hint="Get your API key at platform.openai.com"
                persistent-hint
                class="mb-4"
              >
                <template #message>
                  Get your API key at
                  <a
                    href="https://platform.openai.com/api-keys"
                    target="_blank"
                    class="text-primary text-decoration-none"
                    >platform.openai.com</a
                  >
                </template>
              </v-text-field>
              <v-text-field
                v-model="deviceConfig.google_api_key"
                label="Google Gemini API key"
                variant="outlined"
                density="compact"
                type="password"
                hint="Get your API key at aistudio.google.com"
                persistent-hint
                class="mb-4"
              >
                <template #message>
                  Get your API key at
                  <a
                    href="https://aistudio.google.com/app/apikey"
                    target="_blank"
                    class="text-primary text-decoration-none"
                    >aistudio.google.com</a
                  >
                </template>
              </v-text-field>

              <v-divider class="my-4" />
              <div class="text-body-1 font-weight-medium mb-4">
                Server-side AI generation
              </div>

              <AiFields
                :model-value="frameAi"
                :providers="[{ title: 'None', value: '' }, ...AI_PROVIDERS]"
                @update:model-value="setFrameAi"
              />
            </v-tabs-window-item>

            <!-- Palette Tab (matches device webapp PaletteCalibration) -->
            <v-tabs-window-item value="palette">
              <v-row class="mt-2">
                <v-col
                  v-for="colorName in paletteColors"
                  :key="colorName"
                  cols="6"
                  md="4"
                  lg="2"
                >
                  <v-card variant="outlined">
                    <div
                      class="color-swatch"
                      :style="{
                        backgroundColor: `rgb(${devicePalette[colorName].r}, ${devicePalette[colorName].g}, ${devicePalette[colorName].b})`,
                      }"
                    />
                    <v-card-text class="pa-2">
                      <div class="text-subtitle-2 text-capitalize mb-2">
                        {{ colorName }}
                      </div>
                      <v-text-field
                        v-model.number="devicePalette[colorName].r"
                        label="R"
                        type="number"
                        :min="0"
                        :max="255"
                        density="compact"
                        variant="outlined"
                        class="mb-1"
                      />
                      <v-text-field
                        v-model.number="devicePalette[colorName].g"
                        label="G"
                        type="number"
                        :min="0"
                        :max="255"
                        density="compact"
                        variant="outlined"
                        class="mb-1"
                      />
                      <v-text-field
                        v-model.number="devicePalette[colorName].b"
                        label="B"
                        type="number"
                        :min="0"
                        :max="255"
                        density="compact"
                        variant="outlined"
                      />
                    </v-card-text>
                  </v-card>
                </v-col>
              </v-row>
              <v-btn
                variant="text"
                color="error"
                size="small"
                class="mt-2"
                @click="Object.assign(devicePalette, defaultPalette())"
                >Reset to defaults</v-btn
              >
            </v-tabs-window-item>

            <!-- Grayscale Calibration Tab (mirrors device webapp GrayscaleCalibration) -->
            <v-tabs-window-item value="grayscale">
              <v-alert
                type="info"
                variant="tonal"
                density="compact"
                class="mt-2 mb-4"
              >
                Calibrate the measured luminance of your grayscale panel. These
                two values are the relative luminance (Y, 0&ndash;1) of full
                black and full white as displayed by your specific panel. They
                drive the grayscale dithering and dynamic-range compression.
              </v-alert>

              <p class="text-body-2 mb-4">
                Keeping <strong>black luminance at 0</strong> renders shadows as
                pure black for a punchier, higher-contrast result. Raising it
                toward your panel's real black makes the on-screen preview match
                what the panel actually shows (WYSIWYG). You can measure these
                by displaying a full-black image, then a full-white image, and
                metering the panel's luminance.
              </p>

              <v-row>
                <v-col cols="12" md="6">
                  <v-text-field
                    v-model.number="grayscaleCal.black_y"
                    label="Black luminance (Y)"
                    type="number"
                    :min="0"
                    :max="1"
                    :step="0.001"
                    variant="outlined"
                    density="compact"
                    hint="Measured relative luminance of full black (0–1). 0 keeps shadows pure black."
                    persistent-hint
                  />
                </v-col>
                <v-col cols="12" md="6">
                  <v-text-field
                    v-model.number="grayscaleCal.white_y"
                    label="White luminance (Y)"
                    type="number"
                    :min="0"
                    :max="1"
                    :step="0.01"
                    variant="outlined"
                    density="compact"
                    hint="Measured relative luminance of full white (0–1). Default 0.65."
                    persistent-hint
                  />
                </v-col>
                <v-col cols="12" md="6">
                  <v-text-field
                    v-model.number="grayscaleCal.gamma"
                    label="Mid-tone gamma"
                    type="number"
                    :min="0.2"
                    :max="4"
                    :step="0.05"
                    variant="outlined"
                    density="compact"
                    hint="Mid-level shaping; 1.0 = neutral, >1 darkens mid-tones. Default 1.42."
                    persistent-hint
                  />
                </v-col>
              </v-row>

              <v-btn
                variant="text"
                color="error"
                size="small"
                class="mt-2"
                @click="
                  Object.assign(grayscaleCal, {
                    black_y: 0.009,
                    white_y: 0.65,
                    gamma: 1.42,
                  })
                "
                >Reset to defaults</v-btn
              >
            </v-tabs-window-item>

            <!-- Firmware Tab: what the frame's firmware reports of these -->
            <v-tabs-window-item v-if="!isAddingDevice" value="firmware">
              <div v-if="editingDevice.firmware_version" class="text-body-2">
                Current version: {{ editingDevice.firmware_version }}
              </div>
              <ReleaseChannel
                v-if="editingDevice.id && showsReleaseChannel"
                :key="editingDevice.id + ':' + editingDeviceSavedHost"
                class="mt-4"
                :device-id="editingDevice.id"
                :host="editingDeviceSavedHost"
              />
              <div v-else class="text-body-2 text-medium-emphasis mt-4">
                Save the frame's new address to see its release channel.
              </div>
              <v-switch
                v-if="deviceSupportsAutoUpdate"
                v-model="deviceConfig.auto_update"
                label="Update firmware automatically"
                color="primary"
                density="compact"
                class="mt-4"
                hint="Checks daily and installs available updates. Returning from Dev to Stable requires a manual install."
                persistent-hint
              ></v-switch>
            </v-tabs-window-item>
          </v-tabs-window>
        </v-card-text>
        <v-card-actions>
          <v-btn
            v-if="!isAddingDevice"
            color="info"
            variant="text"
            size="small"
            :loading="syncingFromDevice"
            :disabled="!scheduleSourcesReady"
            @click="syncFromDevice"
          >
            <v-icon start>mdi-sync</v-icon>
            Sync from frame
          </v-btn>
          <v-spacer></v-spacer>
          <v-btn
            color="grey"
            variant="text"
            @click="showEditDeviceDialog = false"
            >Cancel</v-btn
          >
          <!-- A disabled button doesn't show its own tooltip -->
          <v-tooltip location="top" :disabled="!saveNote" :text="saveNote">
            <template #activator="{ props: tip }">
              <span v-bind="tip">
                <v-btn
                  color="primary"
                  @click="saveDevice"
                  :loading="savingDeviceConfig"
                  :disabled="
                    framePasswordBusy ||
                    (!isAddingDevice &&
                      (deviceConfigState !== 'ready' || !deviceNeedsSave))
                  "
                  >{{ isAddingDevice ? 'Add' : 'Save' }}</v-btn
                >
              </span>
            </template>
          </v-tooltip>
        </v-card-actions>
      </v-card>
    </v-dialog>

    <ConfirmDialog ref="confirmDialog" />
  </div>
</template>

<script setup lang="ts">
import {
  computed,
  nextTick,
  onMounted,
  onUnmounted,
  reactive,
  ref,
  watch,
} from 'vue';
import { useDisplay } from 'vuetify';
import { VBottomNavigation } from 'vuetify/components';
import { useSettingsStore } from '../stores/settings';
import { inUseMessage } from '../utils/inUse';
import {
  CALENDAR_SOURCE,
  CONNECTION_SOURCES,
  useConnectionsStore,
  type Connection,
} from '../stores/connections';
import { useGalleryStore } from '../stores/gallery';
import { usePagesStore } from '../stores/pages';
import { useAuthStore } from '../stores/auth';
import { useSnackbar } from '../composables/useSnackbar';
import { usePageLocation } from '../composables/usePageLocation';
import { useFramePasswordPrompt } from '../composables/useFramePasswordPrompt';
import { isFrameAuthRefusal } from '../utils/frameAuth';
import {
  api,
  listDevices,
  addDevice,
  deleteDevice,
  updateDevice,
  setDeviceHttpPassword,
  changeFramePassword,
  refreshDevice,
  wakeDevice,
  type AiSettings,
  type Device,
  type LayoutSettings,
  type PhotoChoice,
  type Spots,
  getDeviceConfig,
  updateDeviceConfig,
  getScheduleAlbums,
  setScheduleAlbums,
  setScheduleBinding,
} from '../api';
import Gallery from './Gallery.vue';
import ConfirmDialog from './ConfirmDialog.vue';
import FramesTab from './FramesTab.vue';
import FrameView from './FrameView.vue';
import PhotosTab from './PhotosTab.vue';
import WebAddressFields from './WebAddressFields.vue';
import { addressesIn, addressProblem } from '../utils/webAddresses';
import AddConnectionDialog from './AddConnectionDialog.vue';
import CalendarConnectionCard from './CalendarConnectionCard.vue';
import { cardComponentFor } from './connectionCards';
import { newFramePasswordProblem } from '../utils/framePassword';
import { getApiError } from '../utils/errors';
import {
  dataOn,
  onPage,
  knownPlace,
  setupsOf,
  unfinishedOn,
  type FrameData,
} from '../utils/pageSetup';
import { photoChoiceOf } from '../utils/photoChoice';
import AlbumPicker from './AlbumPicker.vue';
import SecurityTab from './SecurityTab.vue';
import RotationSchedule from './RotationSchedule.vue';
import ReleaseChannel from './ReleaseChannel.vue';
import ScheduleBindingEditor from './ScheduleBindingEditor.vue';
import AddWidgets from './AddWidgets.vue';
import AiFields from './AiFields.vue';
import HomeAssistantForm from './HomeAssistantForm.vue';
import LayoutPreview from './LayoutPreview.vue';
import CreateTab from './CreateTab.vue';
import PagesTab from './PagesTab.vue';
import ProcessingPreview from './ProcessingPreview.vue';
import PageSetup from './PageSetup.vue';
import CollageField from './CollageField.vue';
import type { Panel } from '../utils/processingPreview';
import {
  intervalToCron,
  cronToInterval,
  describeCard,
  isValidCron,
} from '../utils/cron';
import { PHOTO } from '../utils/pages';
import {
  emptyBinding,
  fetchesFromServer,
  isServerImageUrl,
  flattenCron,
  rotationSourceItems,
  scheduleValid,
  cardFromSchedule,
  schedulesForFrame,
  schedulesFromConfig,
  schedulesFromCron,
  type RotationSource,
  type ScheduleBindingDraft,
  type ScheduleItem,
} from '../utils/schedules';
import {
  albumOptionsForDevice,
  AI_PROVIDERS,
  ORDERED_SOURCES,
  ROTATION_ORDERS,
  connectionIdOfKey,
  deviceURL,
  deviceNameToHostname,
  deviceSourceItems as buildDeviceSourceItems,
  deviceSourceKeyFor as sourceKeyFor,
  hhmmToMinutes,
  imageUrlFor,
  statusUrlRule,
  defaultPaletteOf,
  inksOf,
  isGrayscaleDisplay,
  isUpsideDown,
  withoutMissingInks,
  usualRotation,
  matchingPreset,
  minutesToHHMM,
  orientationOptions as panelOrientationOptions,
  parseStoredJSON,
  sourceOfKey,
  type DeviceSourceItem,
} from '../utils/deviceSettings';
import {
  DEFAULT_TZ_RULE,
  TIMEZONE_NAMES,
  browserTimeZone,
  choiceForRule,
  ruleForZone,
  tzRuleProblem,
  zoneCaveat,
} from '../utils/timezone';

// phone: narrower than 600 px; smAndDown: small tablets too
const { xs: phone, smAndDown } = useDisplay();
const store = useSettingsStore();
const connectionsStore = useConnectionsStore();
const pagesStore = usePagesStore();
// Whether a connection-backed source has at least one connection; drives the
// per-frame album pickers.
const hasConnections = (source: string) =>
  connectionsStore.bySource(source).length > 0;

// The card of the connection being viewed. Its album or topic selection
// lives in the card; Settings only asks it to offer a sync when the user
// moves to another source.
const activeCard = ref<any>(null);
const showAddConnection = ref(false);
// The Google connection the OAuth callback just connected (?connection=),
// so its card is scrolled into view.
const focusConnectionId = ref<number | undefined>(undefined);
// Per-device gallery album bindings (the gallery's own folders).
const deviceGalleryAlbumIds = ref<number[]>([]);
const deviceGallerySyncedAlbums = ref<any[]>([]);
// Per-device Immich album bindings (Part B)
const deviceImmichAlbumIds = ref<number[]>([]);
const deviceImmichSyncedAlbums = ref<any[]>([]);
// Per-device Nextcloud Memories album bindings.
const deviceNextcloudAlbumIds = ref<number[]>([]);
const deviceNextcloudSyncedAlbums = ref<any[]>([]);
// Per-device Synology album bindings (Part C)
const deviceSynologyAlbumIds = ref<number[]>([]);
const deviceSynologySyncedAlbums = ref<any[]>([]);
// Per-device topic bindings (Unsplash / Pexels topics are albums too).
const deviceUnsplashAlbumIds = ref<number[]>([]);
const deviceUnsplashSyncedAlbums = ref<any[]>([]);
const devicePexelsAlbumIds = ref<number[]>([]);
const devicePexelsSyncedAlbums = ref<any[]>([]);
const galleryStore = useGalleryStore();
// Only to know whether the session is still on when a load finishes: a
// list requested before a logout must not open the password prompt after.
const authStore = useAuthStore();
// The photo source open in the Photos tab: 'gallery' or one connection
// ('conn:<id>'); empty for none.
const {
  tab: activeMainTab,
  source: sourceKey,
  frame: openFrame,
  provider: pendingProvider,
} = usePageLocation(() => discardView());
const settingsTab = ref('general');
const aiKeys = ref<HTMLElement>();
const openAiKeys = async () => {
  activeMainTab.value = 'settings';
  settingsTab.value = 'general';
  // The tab may be there for the first time, and is laid out after it is
  await nextTick();
  setTimeout(() => aiKeys.value?.scrollIntoView());
};
const activeConnectionId = computed(() => {
  const m = /^conn:(\d+)$/.exec(sourceKey.value);
  return m ? Number(m[1]) : null;
});
const activeConnection = computed(() => {
  if (activeConnectionId.value == null) return undefined;
  const c = connectionsStore.byId(activeConnectionId.value);
  // Only photo sources are viewed here; a calendar account is not one.
  return c && CONNECTION_SOURCES.includes(c.source) ? c : undefined;
});
// Props only the Google card takes (its OAuth round trip).
const activeCardProps = computed(() =>
  activeConnection.value?.source === 'google_photos'
    ? {
        beforeConnect: saveSettingsInternal,
        focus: activeConnection.value.id === focusConnectionId.value,
      }
    : {}
);
const sourceSettings = ref<any>(null);
const showSourceSettings = () =>
  sourceSettings.value?.$el.scrollIntoView({ behavior: 'smooth' });
const confirmDialog = ref();
// Passed to the connection cards so they ask through the same dialog.
const confirmPrompt = (message: string): Promise<boolean> =>
  confirmDialog.value.open(message);
// A notice with only OK: what could not be done and why.
const informPrompt = (message: string, title?: string): Promise<void> =>
  confirmDialog.value.inform(message, title);

// Image Source Binding State
const useThisServer = ref(true);
// Write-only input for a frame whose own HTTP API needs a password. Never
// populated from the server, which only reports http_password_set.
const deviceHttpPassword = ref('');
// Reveals the password input when adding a frame. Most frames are open, so
// the field stays out of the way until it is actually needed.
const deviceNeedsPassword = ref(false);
watch(deviceNeedsPassword, (needs) => {
  if (!needs) deviceHttpPassword.value = '';
});

// The prompt for the frame's password, shared with the device list and the
// gallery. promptIfNeeded asks on its own when the list loads with a
// refusing frame; promptFramePassword asks for one device on request.
const {
  state: framePasswordPrompt,
  promptFramePassword,
  promptIfNeeded,
} = useFramePasswordPrompt();

// mirrorFramePasswordState copies what the server reports after a password
// was stored or forgotten onto both copies of the device: the list item
// (the badge) and the dialog's (its notice and field labels).
function mirrorFramePasswordState(
  id: number,
  res: {
    http_password_set: boolean;
    auth_required: boolean;
    auth_failed_at: string | null;
  }
) {
  for (const target of [
    availableDevices.value.find((d: Device) => d.id === id),
    editingDevice.id === id ? editingDevice : undefined,
  ]) {
    if (!target) continue;
    target.http_password_set = res.http_password_set;
    target.auth_required = res.auth_required;
    target.auth_failed_at = res.auth_failed_at;
  }
}

// promptForEditingDevice asks for the password of the device in the dialog.
// The list item is what the prompt updates, so the dialog's copy is brought
// in step afterwards.
async function promptForEditingDevice() {
  const id = editingDevice.id;
  if (!id) return { saved: false as const };
  const listed = availableDevices.value.find((d: Device) => d.id === id);
  const result = await promptFramePassword(listed ?? (editingDevice as Device));
  if (listed && editingDevice.id === id) {
    editingDevice.http_password_set = listed.http_password_set;
    editingDevice.auth_required = listed.auth_required;
    editingDevice.auth_failed_at = listed.auth_failed_at;
  }
  return result;
}

// reflectFrameRefusal shows a refusal the server has just recorded -- after
// a sync or push it refused -- in the list and in the dialog's copy of the
// device, before the user is asked for the password: the chip and the
// notice then stay up if the answer is "Not now".
async function reflectFrameRefusal(id: number) {
  await loadDevices();
  const listed = availableDevices.value.find((d: Device) => d.id === id);
  if (listed && editingDevice.id === id) {
    editingDevice.http_password_set = listed.http_password_set;
    editingDevice.auth_required = listed.auth_required;
    editingDevice.auth_failed_at = listed.auth_failed_at;
  }
}

async function clearDeviceHttpPassword() {
  if (!editingDevice.id) return;
  try {
    const res = await setDeviceHttpPassword(editingDevice.id, '');
    // Keep the list in sync too, or reopening the device without saving
    // would still show a stored password.
    mirrorFramePasswordState(editingDevice.id, res);
    deviceHttpPassword.value = '';
    showMessage(
      res.verified
        ? 'Forgot the stored frame password. The frame does not ask for one.'
        : `Forgot the stored frame password. ${res.warning ?? ''}`.trim()
    );
  } catch (e: unknown) {
    showMessage(getApiError(e, 'Could not forget the password.'), true);
  }
}

// "Password on the frame": changes the frame itself, through the server.
const framePasswordFormOpen = ref(false);
const newFramePassword = ref('');
const newFramePasswordRepeat = ref('');
// Mismatch errors only once the user has tried to apply, not while typing.
const framePasswordTouched = ref(false);
const framePasswordBusy = ref(false);
const framePasswordNote = ref<{
  type: 'success' | 'warning' | 'error';
  text: string;
} | null>(null);
// The server acts on the device's SAVED host. With an unsaved edit of the
// Host field, the action would hit a different frame than the one shown.
const framePasswordHostUnsaved = computed(() => {
  const saved = availableDevices.value.find(
    (d: Device) => d.id === editingDevice.id
  );
  return !!saved && saved.host !== editingDevice.host;
});
// A password typed into "Frame password" but not saved yet: the change
// would sign in with the old stored one instead (a likely wrong guess
// against the frame), and a later Save would overwrite the new one.
const framePasswordTypedUnsaved = computed(
  () => deviceHttpPassword.value !== ''
);
// Not while the dialog is saving either: its Save may store a typed
// password, which must not interleave with a change on the frame. (Save is
// disabled during a change, for the same reason.)
const framePasswordReady = computed(
  () =>
    !!editingDevice.host &&
    !framePasswordHostUnsaved.value &&
    !framePasswordTypedUnsaved.value &&
    !savingDeviceConfig.value
);
const framePasswordProblem = computed(() =>
  newFramePasswordProblem(newFramePassword.value, newFramePasswordRepeat.value)
);

// Bumped each time the dialog opens on a device, so a request still in
// flight from an earlier opening -- of this device or another -- leaves the
// new one alone.
let framePasswordGeneration = 0;

function resetFramePasswordState() {
  framePasswordBusy.value = false;
  framePasswordFormOpen.value = false;
  newFramePassword.value = '';
  newFramePasswordRepeat.value = '';
  framePasswordTouched.value = false;
  framePasswordNote.value = null;
}

function openFramePasswordForm() {
  resetFramePasswordState();
  framePasswordFormOpen.value = true;
}

function closeFramePasswordForm() {
  const note = framePasswordNote.value;
  resetFramePasswordState();
  framePasswordNote.value = note;
}

async function sendFramePassword(password: string) {
  // The dialog can be closed and reopened while this is in flight: the
  // result belongs to the device it was sent for, and to that opening.
  const deviceId = editingDevice.id;
  if (!deviceId) return false;
  const generation = framePasswordGeneration;
  const stillOpen = () => framePasswordGeneration === generation;
  framePasswordBusy.value = true;
  framePasswordNote.value = null;
  try {
    const res = await changeFramePassword(
      deviceId,
      password,
      editingDevice.host ?? ''
    );
    if (!stillOpen()) {
      // A later opening may have changed it again since: ask the server,
      // which saw the changes in order, rather than trust this result.
      await loadDevices();
      // And if that later opening is of this same device, its flag too.
      const fresh = availableDevices.value.find(
        (d: Device) => d.id === deviceId
      );
      if (fresh && editingDevice.id === deviceId) {
        editingDevice.http_password_set = fresh.http_password_set;
      }
      return false;
    }
    // The change also cleared the refusal flag, the old password being
    // gone with whatever it was refused for: the badge goes with it.
    mirrorFramePasswordState(deviceId, res);
    const others =
      password === ''
        ? 'The frame no longer requires a password. The Home Assistant integration and the mobile app keep working; you can remove the password from them.'
        : 'Give the new password to the Home Assistant integration and the mobile app too, or they can no longer reach the frame.';
    framePasswordNote.value = res.verified
      ? { type: 'success', text: `Done. ${others}` }
      : {
          type: 'warning',
          text: `${res.warning || 'The frame accepted the change, but it could not be confirmed.'} ${others}`,
        };
    return true;
  } catch (e: unknown) {
    if (stillOpen()) {
      framePasswordNote.value = {
        type: 'error',
        text: getApiError(e, 'Could not change the password on the frame.'),
      };
    } else {
      showMessage(
        getApiError(e, 'Could not change the password on the frame.'),
        true
      );
    }
    return false;
  } finally {
    if (stillOpen()) framePasswordBusy.value = false;
  }
}

async function applyFramePassword() {
  framePasswordTouched.value = true;
  if (framePasswordProblem.value) return;
  // false as well when the dialog moved on to another device meanwhile.
  const ok = await sendFramePassword(newFramePassword.value);
  if (ok) closeFramePasswordForm();
}

async function turnOffFramePassword() {
  const ok = await confirmDialog.value.open(
    'The frame will no longer ask for a password: anyone on your network can then open its web page and change its settings. The server stops sending the password.',
    'Turn off password protection?'
  );
  if (!ok) return;
  await sendFramePassword('');
}

// What the frame draws from, as one dropdown value: a built-in source by
// name, one connection ('conn:<id>'), or every connection of a provider
// ('any:<source>'). The device record stores it as source +
// image_connection_id (null = any).
const deviceSourceKey = ref('gallery');
const deviceSourceKeyFor = (
  source: string,
  connectionId: number | null | undefined
) => sourceKeyFor(source, connectionId, connectionsStore.connections);
// The source type the key stands for ('' until a device is loaded).
const selectedSource = computed(() =>
  sourceOfKey(deviceSourceKey.value, connectionsStore.connections)
);
// The connection the key names, or null for a built-in or 'any'.
const selectedConnectionId = computed(() =>
  connectionIdOfKey(deviceSourceKey.value)
);
const deviceSourceItems = computed<DeviceSourceItem[]>(() =>
  buildDeviceSourceItems(connectionsStore.connections, deviceSourceKey.value)
);

// The frame rotates from a URL: by its mode, or by a schedule's source.
const deviceUsesUrl = computed(() =>
  deviceSupportsSchedules.value
    ? (deviceConfig.rotate_schedules as ScheduleItem[]).some(
        (s) => s.source === 'url'
      )
    : deviceConfig.rotation_mode === 'url'
);
// The source of a frame without schedules of its own settings
const deviceRotationSource = computed<RotationSource>({
  get: () =>
    !deviceUsesUrl.value ? 'storage' : useThisServer.value ? 'server' : 'url',
  set(source) {
    deviceConfig.rotation_mode = source === 'storage' ? 'storage' : 'url';
    if (source !== 'storage') useThisServer.value = source === 'server';
  },
});
// The image URL this server gives frames
const serverImageUrl = computed(() => getImageUrl());
// URLs the server knows the frame fetches from it at, whatever the host
const serverUrls = ref<string[]>([]);
const isServerUrl = (url: string) =>
  isServerImageUrl(url, form.device_image_base_url, window.location.hostname) ||
  serverUrls.value.includes(url.trim());
// The frame fetches from this server: a schedule does, or its URL is this
// server's
const serverSource = computed(() =>
  deviceSupportsSchedules.value
    ? (deviceConfig.rotate_schedules as ScheduleItem[]).some((s) =>
        scheduleFromServer(s)
      )
    : useThisServer.value && deviceUsesUrl.value
);

// A schedule's own photo source, edited in its dialog.
const scheduleSourceOf = (key: string) =>
  sourceOfKey(key, connectionsStore.connections);
const syncedAlbumsBySource: Record<string, { value: any[] }> = {
  gallery: deviceGallerySyncedAlbums,
  immich: deviceImmichSyncedAlbums,
  nextcloud_memories: deviceNextcloudSyncedAlbums,
  synology_photos: deviceSynologySyncedAlbums,
  unsplash: deviceUnsplashSyncedAlbums,
  pexels: devicePexelsSyncedAlbums,
};
const scheduleAlbumOptions = (key: string, selected: number[]) => {
  const source = scheduleSourceOf(key);
  const bound = connectionIdOfKey(key);
  return albumOptionsForDevice(
    syncedAlbumsBySource[source]?.value || [],
    selected,
    bound,
    !bound && connectionsStore.hasSeveral(source)
  );
};
const scheduleBindingLabel = (b: ScheduleBindingDraft) =>
  b.key === 'page'
    ? (pagesStore.byId(b.page_id)?.name ?? 'Page')
    : scheduleSourceLabel(b);
const scheduleSourceLabel = (b: ScheduleBindingDraft) => {
  const item = deviceSourceItems.value.find((i) => i.value === b.key);
  if (!item) return scheduleSourceOf(b.key) || b.key;
  return item.group && item.group !== item.title
    ? `${item.group} · ${item.title}`
    : item.title;
};
// What the frame has AI Generation make, which its schedules can replace
const frameAi = computed<AiSettings>(() => ({
  provider: editingDevice.ai_provider || '',
  model: editingDevice.ai_model || '',
  prompt: editingDevice.ai_prompt || '',
}));
const setFrameAi = ({ provider, model, prompt }: AiSettings) => {
  editingDevice.ai_provider = provider;
  editingDevice.ai_model = model;
  editingDevice.ai_prompt = prompt;
};
// Those of the frame, which its schedules can replace
const deviceAddresses = ref('');
const aiServices = computed(() =>
  AI_PROVIDERS.map((p) => p.value).filter((p) => hasSecret(`${p}_api_key`))
);
// What a frame or schedule has on a page: complete, and changed since the server
// had it. Only a change is sent: a page can have got more widgets since.
const pageReady = (id: number | null, setups: Record<number, Spots>) => {
  const page = pagesStore.byId(id);
  const { widgets, layouts } = pagesStore;
  return (
    !!page &&
    !unfinishedOn(page, setups[page.id] ?? {}, widgets, layouts).length
  );
};
let storedSetups = new Map<string, string>();
const setupKey = (schedule: string, page: number) => `${schedule}/${page}`;
const changedSpots = (
  schedule: string,
  page: number | null | undefined,
  setups: Record<number, Spots>
): Spots | undefined => {
  const spots = page ? setups[page] : undefined;
  if (!spots || !page) return undefined;
  const stored = storedSetups.get(setupKey(schedule, page));
  return stored === JSON.stringify(spots) ? undefined : spots;
};
// Of a frame without schedules
const deviceSetups = ref<Record<number, Spots>>({});
const takeSetups = (device: Device) => {
  deviceSetups.value = setupsOf(device.page_setups, '');
  storedSetups = new Map(
    (device.page_setups ?? []).map((s) => [
      setupKey(s.schedule_id, s.page_id),
      JSON.stringify(s.spots ?? {}),
    ])
  );
};
// The photos it had before a page was chosen, to start the page with
const photosBefore = ref<PhotoChoice>();
watch(deviceSourceKey, (key, from) => {
  const source = scheduleSourceOf(from);
  // Not while a frame's own are loaded
  if (!scheduleSourcesReady.value || key !== 'page') return;
  if (!source || source === 'page') return;
  photosBefore.value = photosOf(from);
});
function photosOf(key: string): PhotoChoice {
  const source = scheduleSourceOf(key);
  return photoChoiceOf(
    {
      ...emptyBinding(),
      key,
      rotation_order: editingDevice.rotation_order || 'random',
      collage: !!editingDevice.enable_collage,
      album_ids: [...(frameAlbumIds[source]?.value ?? [])],
    },
    source,
    { ai: frameAi.value, addresses: deviceAddresses.value }
  );
}
const usePage = (id: number, spots: Spots) => {
  if (!showEditDeviceDialog.value) return;
  deviceSourceKey.value = 'page';
  editingDevice.page_id = id;
  deviceSetups.value = { ...deviceSetups.value, [id]: spots };
};

// AI Generation has nothing to make without a description, nor has a schedule
// on web addresses or a page anything to show without one
const scheduleBindingReady = (b: ScheduleBindingDraft) => {
  const source = scheduleSourceOf(b.key);
  if (source === 'page') return pageReady(b.page_id, b.setups);
  if (source === 'url_proxy') {
    return !addressProblem(b.addresses ?? deviceAddresses.value);
  }
  if (source !== 'ai_generation') return true;
  const ai = b.ai || frameAi.value;
  return !!ai.provider && !!ai.prompt.trim();
};
const scheduleFromServer = (s: ScheduleItem) =>
  deviceSupportsSchedules.value && fetchesFromServer(s, isServerUrl);

// Each schedule's binding, with its albums, as the server has it.
const loadScheduleBindings = async (
  device: Device,
  generation = editLoadGeneration
) => {
  if (generation !== editLoadGeneration) return;
  loadedScheduleBindings = new Set();
  if (!deviceSupportsSchedules.value) return;
  const bindings = device.schedule_bindings || [];
  await Promise.all(
    (deviceConfig.rotate_schedules as ScheduleItem[]).map(async (s) => {
      const b = bindings.find((x) => x.schedule_id === s.id);
      if (!s.id || !b) return;
      loadedScheduleBindings.add(s.id);
      // null when they can't be loaded, so a save leaves them alone
      let albumIds: number[] | null = [];
      if (ORDERED_SOURCES.includes(b.source)) {
        try {
          albumIds = await getScheduleAlbums(device.id, s.id, b.source);
        } catch {
          albumIds = null;
        }
      }
      if (generation !== editLoadGeneration) return;
      s.binding = {
        key: deviceSourceKeyFor(b.source, b.image_connection_id),
        rotation_order: b.rotation_order || 'random',
        collage: b.collage ?? !!device.enable_collage,
        album_ids: albumIds,
        albums: ORDERED_SOURCES.includes(b.source)
          ? { [b.source]: albumIds }
          : {},
        ai: b.ai_prompt
          ? {
              provider: b.ai_provider || '',
              model: b.ai_model || '',
              prompt: b.ai_prompt,
            }
          : null,
        addresses: b.image_urls?.length ? b.image_urls.join('\n') : null,
        page_id: b.page_id ?? null,
        setups: setupsOf(device.page_setups, s.id),
      };
    })
  );
};

// The frame's own album selection per source, and the sources whose
// selection didn't load.
const frameAlbumIds: Record<string, { value: number[] }> = {
  gallery: deviceGalleryAlbumIds,
  immich: deviceImmichAlbumIds,
  nextcloud_memories: deviceNextcloudAlbumIds,
  synology_photos: deviceSynologyAlbumIds,
  unsplash: deviceUnsplashAlbumIds,
  pexels: devicePexelsAlbumIds,
};
const frameAlbumsUnread = ref(new Set<string>());
// The frame's album selections loading, which the prefill waits for
let frameAlbumsLoaded: Promise<void> = Promise.resolve();
// False while the schedules' photo sources load: the schedules can't be
// edited nor the frame saved until each has its selection
const scheduleSourcesReady = ref(true);
// Counts the openings of the edit dialog, so a load another frame's dialog
// started is dropped when it finishes
let editLoadGeneration = 0;
// Whether the dialog shows the edited frame's own settings
const deviceConfigState = ref<'loading' | 'ready' | 'failed'>('ready');

// Whether the albums a frame has of a source are not known
const albumsUnread = (source: string) =>
  ORDERED_SOURCES.includes(source) &&
  (frameAlbumsUnread.value.has(source) ||
    (source !== 'gallery' && !hasConnections(source)));

// A schedule fetching from here without a binding of its own is served the
// frame's source, so its dialog starts from that, the frame's albums
// included; saving makes it the schedule's own. Albums that couldn't be read
// are null, so a save refuses rather than widen the selection.
const prefillUnboundSchedules = () => {
  if (!deviceSupportsSchedules.value || !editingDevice.source) return;
  const source = editingDevice.source;
  const ordered = ORDERED_SOURCES.includes(source);
  const unread = albumsUnread(source);
  for (const s of deviceConfig.rotate_schedules as ScheduleItem[]) {
    if (!s.id || loadedScheduleBindings.has(s.id) || !scheduleFromServer(s)) {
      continue;
    }
    const ids = !ordered
      ? []
      : unread
        ? null
        : [...(frameAlbumIds[source]?.value || [])];
    s.binding = {
      key: deviceSourceKeyFor(source, editingDevice.image_connection_id),
      rotation_order: editingDevice.rotation_order || 'random',
      collage: !!editingDevice.enable_collage,
      album_ids: ids,
      albums: ordered ? { [source]: ids && [...ids] } : {},
      ai: null,
      addresses: null,
      page_id: editingDevice.page_id ?? null,
      setups: { ...deviceSetups.value },
    };
  }
};

// A schedule's album selection for a source; [] when it has none stored,
// null when it can't be read.
const loadScheduleAlbums = async (
  scheduleId: string,
  source: string
): Promise<number[] | null> => {
  if (!editingDevice.id || !loadedScheduleBindings.has(scheduleId)) return [];
  try {
    return await getScheduleAlbums(editingDevice.id, scheduleId, source);
  } catch {
    return null;
  }
};

// Albums that didn't load are kept as they are, but a new binding (one
// prefilled from the frame's selection) has none to keep: it would show
// everything.
const unresolvedCopiedAlbums = () =>
  deviceSupportsSchedules.value &&
  (deviceConfig.rotate_schedules as ScheduleItem[]).some(
    (s) =>
      s.id &&
      scheduleFromServer(s) &&
      s.binding.key &&
      !loadedScheduleBindings.has(s.id) &&
      ORDERED_SOURCES.includes(scheduleSourceOf(s.binding.key)) &&
      s.binding.album_ids === null
  );

// Stores the bindings of the schedules that fetch from this server, and
// clears those set back to the frame's photo source. A schedule that stops
// fetching from here keeps its binding: the frame may use it until it has
// the edit, and the server drops it then. False when one failed, said so.
// With only, just that one.
const saveScheduleBindings = async (
  deviceId: number,
  only?: string
): Promise<boolean> => {
  if (!deviceSupportsSchedules.value) return true;
  try {
    for (const s of deviceConfig.rotate_schedules as ScheduleItem[]) {
      if (!s.id || !scheduleFromServer(s)) continue;
      if (only && s.id !== only) continue;
      const b = s.binding;
      if (!b.key) {
        if (loadedScheduleBindings.has(s.id)) {
          await setScheduleBinding(deviceId, s.id, '');
          loadedScheduleBindings.delete(s.id);
        }
        continue;
      }
      const source = scheduleSourceOf(b.key);
      await setScheduleBinding(
        deviceId,
        s.id,
        source,
        connectionIdOfKey(b.key),
        b.rotation_order,
        source === 'ai_generation'
          ? b.ai || { provider: '', model: '', prompt: '' }
          : undefined,
        source === 'url_proxy' && b.addresses !== null
          ? addressesIn(b.addresses)
          : undefined,
        source === 'page' ? b.page_id : undefined,
        source === 'page' ? changedSpots(s.id, b.page_id, b.setups) : undefined,
        ORDERED_SOURCES.includes(source) ? b.collage : undefined
      );
      loadedScheduleBindings.add(s.id);
      if (source === 'page' && b.page_id && b.setups[b.page_id]) {
        storedSetups.set(
          setupKey(s.id, b.page_id),
          JSON.stringify(b.setups[b.page_id])
        );
      }
      if (ORDERED_SOURCES.includes(source) && b.album_ids !== null) {
        await setScheduleAlbums(deviceId, s.id, source, b.album_ids);
      }
    }
  } catch (e: unknown) {
    const why = getApiError(e, 'unknown error');
    showMessage(
      only
        ? `Not saved: ${why}`
        : `Frame saved, but failed to save the schedules' photo sources: ${why}. Save again to retry.`,
      true
    );
    return false;
  }
  return true;
};

// URL Proxy State
// Calendar accounts (google_calendar connections) and, in the device
// dialog, the calendars of the account the frame uses.
const showAddCalendar = ref(false);
const googleClientReady = computed(
  () =>
    !!(
      form.google_client_id &&
      (form.google_client_secret || hasSecret('google_client_secret'))
    )
);
const calendarConnections = computed(() =>
  connectionsStore.bySource(CALENDAR_SOURCE)
);
const calendarAccounts = computed(() =>
  calendarConnections.value.filter((c) => c.connected)
);
// Edit Device State
const showEditDeviceDialog = ref(false);
const editingDevice = reactive<Partial<Device>>({});
// The host the device was saved with: the server clears the stored frame
// password when it changes (it was entered for the frame at the old address)
const editingDeviceSavedHost = ref('');
const deviceHostMoved = computed(
  () =>
    !!editingDevice.id &&
    (editingDevice.host || '').trim() !== editingDeviceSavedHost.value.trim()
);
const showsReleaseChannel = computed(
  () =>
    showEditDeviceDialog.value &&
    !!editingDevice.id &&
    !!editingDeviceSavedHost.value &&
    !deviceHostMoved.value
);
const deviceDialogTab = ref('general');
// What the frame's settings from before there were pages still put on a photo
const overlayLeft = computed(() => {
  const d = editingDevice;
  const all = [
    d.show_date && 'the date',
    d.show_photo_date && 'when a photo was taken',
    d.show_weather && 'the weather',
    d.show_calendar && 'events',
  ].filter(Boolean);
  return all.join(', ').replace(/, ([^,]*)$/, ' and $1');
});
const dropOverlay = () => {
  editingDevice.show_date = editingDevice.show_photo_date = false;
  editingDevice.show_weather = editingDevice.show_calendar = false;
};
// Whether there is a photo by itself to preview
const showsOnlyPages = computed(() => {
  if (!serverSource.value) return false;
  if (!deviceSupportsSchedules.value) return selectedSource.value === 'page';
  return (deviceConfig.rotate_schedules as ScheduleItem[]).every(
    (s) => scheduleFromServer(s) && s.binding.key === 'page'
  );
});
const askFramePassword = async (id: number) => {
  await reflectFrameRefusal(id);
  const device = availableDevices.value.find((d) => d.id === id);
  return !!device && (await promptFramePassword(device)).saved;
};
// Taller for the previews above the picture settings
const editDialogHeight = computed(() => {
  if (isAddingDevice.value || smAndDown.value) return undefined;
  return ['autoRotate', 'processing'].includes(deviceDialogTab.value)
    ? 'min(92vh, 860px)'
    : 'min(80vh, 540px)';
});

// Grayscale devices ("gc16", "gc4" for a 4-gray panel, or "bw" for black and
// white) hide the color-only controls — the 6-color palette calibration and
// saturation don't apply.
const isGrayscale = computed(() =>
  isGrayscaleDisplay(editingDevice.display_type)
);
// Panels that dither on-device ("skip-dithering", e.g. a Samsung EMDX) get
// full-color images: dithering, color matching, dynamic-range compression and
// the palette calibration don't apply.
const dithersOnDevice = computed(
  () => editingDevice.display_type === 'skip-dithering'
);
// Don't strand the user on a tab that's hidden for the current device type:
// the Palette tab is color-only; the Grayscale tab is grayscale-only.
watch([isGrayscale, dithersOnDevice], ([gray, skip]) => {
  if ((gray || skip) && deviceDialogTab.value === 'palette') {
    deviceDialogTab.value = 'general';
  } else if (!gray && deviceDialogTab.value === 'grayscale') {
    deviceDialogTab.value = 'general';
  }
});
const savingDeviceConfig = ref(false);
const syncingFromDevice = ref(false);

// Device config (synced remotely to device)
// The frame's last reported WiFi mode is its standalone hotspot (#90)
const deviceOnHotspot = ref(false);
const deviceConfig = reactive<Record<string, any>>({
  auto_rotate: false,
  rotate_schedules: schedulesFromCron(['0 */12 *']) as ScheduleItem[],
  rotation_mode: 'storage',
  image_url: '',
  save_downloaded_images: true,
  sleep_schedule_enabled: false,
  sleep_start_time: '23:00',
  sleep_end_time: '07:00',
  display_orientation: 'landscape',
  display_rotation_deg: undefined as number | undefined,
  auto_update: false,
  ha_url: '',
  // null: not on this frame's firmware
  status_url: null as string | null,
  // The POSIX TZ rule the frame stores, kept verbatim (#128). It is never
  // reduced to an offset: a DST rule used to load as 0 and save as "UTC0".
  timezone: DEFAULT_TZ_RULE,
  deep_sleep_enabled: true,
  bt_wake_enabled: false,
  low_battery_indicator: true,
  low_battery_threshold: 10,
  openai_api_key: '',
  google_api_key: '',
});

let statusUrlRead = '';

// Time zone picker (#128). deviceConfig.timezone is the truth; the picker
// only names it. Picking a zone writes that zone's rule; a rule no zone
// yields shows as a synthesized "Fixed offset" or "Custom rule" entry.
const browserZone = browserTimeZone();
const browserZoneRule = browserZone === null ? null : ruleForZone(browserZone);
// The zone the user picked, kept on show while its rule is still the one
// set: many zones share a rule, and Europe/Berlin must not turn into
// Africa/Ceuta the moment it is chosen. Null after a load, when the
// browser's zone is the best guess for a rule the frame already had.
const tzPicked = ref<string | null>(null);
const tzChoice = computed(() =>
  choiceForRule(deviceConfig.timezone, [tzPicked.value, browserZone])
);
// The picker value for a rule the table cannot name. Not an IANA name.
const TZ_UNNAMED = '(unnamed)';
const tzItems = computed(() => {
  const items = TIMEZONE_NAMES.map((name) => ({ title: name, value: name }));
  const choice = tzChoice.value;
  if (choice.kind === 'fixed') {
    items.unshift({ title: choice.label, value: TZ_UNNAMED });
  } else if (choice.kind === 'custom') {
    items.unshift({ title: 'Custom rule', value: TZ_UNNAMED });
  }
  return items;
});
const tzZone = computed({
  get: () => {
    const choice = tzChoice.value;
    return choice.kind === 'zone' ? choice.name : TZ_UNNAMED;
  },
  set: (name: string | null) => {
    // Re-picking the synthesized entry, or clearing, changes nothing.
    const rule = name === null ? null : ruleForZone(name);
    if (rule === null) return;
    tzPicked.value = name;
    deviceConfig.timezone = rule;
  },
});
const tzProblem = computed(() => tzRuleProblem(deviceConfig.timezone));
const tzHint = computed(() =>
  tzProblem.value === null
    ? `POSIX rule ${deviceConfig.timezone}. The rotation schedule runs in this zone.`
    : 'The rotation schedule runs in this zone.'
);
// Where the frame will not keep the named zone's time exactly, say so.
const tzCaveat = computed(() => {
  const choice = tzChoice.value;
  return choice.kind === 'zone' ? zoneCaveat(choice.name) : null;
});
// The advanced field is opt-in while the picker can name the rule, and
// stays open when it cannot: that is the only place such a rule is editable.
// A load opens it for real when the rule is unnamed, not just by the
// fallback: a rule being typed can pass through a zone's ("GMT0" on the way
// to "GMT0BST,..."), and the fallback alone would unmount the field there.
const tzRuleOpened = ref(false);
const tzRuleShown = computed({
  get: () => tzRuleOpened.value || tzChoice.value.kind !== 'zone',
  set: (shown: boolean) => {
    tzRuleOpened.value = shown;
  },
});
const browserZoneLabel = computed(() =>
  browserZone === null
    ? "Use this browser's time zone"
    : `Use this browser's time zone (${browserZone}${
        browserZoneRule === null ? ', not in the list' : ''
      })`
);
const useBrowserZone = () => {
  if (browserZoneRule === null) return;
  tzPicked.value = browserZone;
  deviceConfig.timezone = browserZoneRule;
};
// On focus Vuetify puts the shown name in the search box, unselected, so
// typing would append to "Africa/Ceuta" and match nothing. Select it, so
// typing replaces it; the name it filled in lands in the box a tick later.
const selectTzSearch = (e: FocusEvent) => {
  const el = e.target;
  if (el instanceof HTMLInputElement) nextTick(() => el.select());
};

// Whether the device firmware understands rotate_cron. Old firmware reports
// only rotate_interval and silently ignores a cron schedule. Best-effort:
// derived from the loaded config, which is the server's stored copy.
const deviceSupportsCron = ref(true);
// Whether it takes rotate_schedules: a source per schedule, and from this
// server a photo source per schedule
const deviceSupportsSchedules = ref(false);
// The schedules bound when the dialog opened, to clear those unbound since
let loadedScheduleBindings = new Set<string>();

// Installing firmware releases unattended exists only on firmware reporting
// auto_update
const deviceSupportsAutoUpdate = ref(false);
// Likewise the Home Assistant URL, which other frames may not have
const deviceSupportsHaUrl = ref(false);
// Boards that can be woken over Bluetooth report the switch
const deviceSupportsBtWake = ref(false);

const upsideDown = computed({
  get: () =>
    isUpsideDown(deviceConfig.display_rotation_deg, editingDevice.board_name),
  set: (on: boolean) => {
    const usual = usualRotation(editingDevice.board_name);
    deviceConfig.display_rotation_deg = on ? 180 - usual : usual;
  },
});

// Device processing settings (synced remotely)
const deviceProcessing = reactive({
  exposure: 1.0,
  saturation: 1.0,
  toneMode: 'contrast',
  contrast: 1.0,
  strength: 0.5,
  shadowBoost: 0.0,
  highlightCompress: 0.0,
  midpoint: 0.5,
  colorMethod: 'rgb',
  ditherAlgorithm: 'floyd-steinberg',
  compressDynamicRange: true,
  scaleMode: 'cover',
  backgroundColor: 'white',
});

// What its preview is made for; read once the palette below is there
const previewPanel = computed<Panel>(() => ({
  displayType: editingDevice.display_type,
  width: editingDevice.width,
  height: editingDevice.height,
  orientation: deviceConfig.display_orientation || editingDevice.orientation,
  colors: withoutMissingInks(devicePalette, editingDevice.display_type),
  grays: grayscaleCal,
}));

// Processing presets from epaper-image-convert library
import {
  getPresetOptions,
  getPreset,
  getDitherOptions,
} from '@aitjcize/epaper-image-convert';

const processingPreset = ref('custom');
const processingPresetOptions = [
  ...getPresetOptions(),
  { value: 'custom', title: 'Custom' },
];
const processingPresets: Record<string, Record<string, any>> = {};
for (const opt of getPresetOptions()) {
  const p = getPreset(opt.value);
  if (p) processingPresets[opt.value] = p;
}
const ditherOptions = getDitherOptions();

// Controls hidden for panels that dither on-device: presets neither match
// on them nor change them, or the preset shows "Custom" for no visible
// reason and applying one edits settings nobody can see
const onDeviceDitherKeys = [
  'colorMethod',
  'ditherAlgorithm',
  'compressDynamicRange',
];
const presetKeyApplies = (k: string) =>
  !(dithersOnDevice.value && onDeviceDitherKeys.includes(k));

const applyProcessingPreset = (name: string) => {
  const preset = processingPresets[name];
  if (preset) {
    Object.assign(
      deviceProcessing,
      Object.fromEntries(
        Object.entries(preset).filter(([k]) => presetKeyApplies(k))
      )
    );
  }
  // 'custom' just keeps current values
};

// Detect current preset on load
// Match preset detection logic from device webapp: only compare keys present in the preset
const presetKeys = [
  'exposure',
  'saturation',
  'toneMode',
  'contrast',
  'strength',
  'shadowBoost',
  'highlightCompress',
  'midpoint',
  'colorMethod',
  'ditherAlgorithm',
  'compressDynamicRange',
];

const detectProcessingPreset = () => {
  processingPreset.value = matchingPreset(
    deviceProcessing,
    processingPresets,
    presetKeys.filter(presetKeyApplies)
  );
};

// Re-detect preset when processing params change
watch(
  deviceProcessing,
  () => {
    detectProcessingPreset();
  },
  { deep: true }
);

// Device color palette (synced remotely)
const paletteColors = computed(() => inksOf(editingDevice.display_type));
const defaultPalette = () => defaultPaletteOf(editingDevice.display_type);
// Whether the frame, or an earlier save, said what its colors are
let paletteKnown = false;
const paletteIsAGuess = () =>
  !paletteKnown &&
  !isGrayscale.value &&
  JSON.stringify(devicePalette) === JSON.stringify(defaultPalette());
const devicePalette = reactive(defaultPalette());

// Grayscale calibration — the panel-measured relative luminance (Y, 0..1)
// of full black / full white. Synced to the device through the same per-device
// palette path as the 6-color palette (color_palette: { black_y, white_y }).
const grayscaleCal = reactive<{
  black_y: number;
  white_y: number;
  gamma: number;
}>({
  black_y: 0.009,
  white_y: 0.65,
  gamma: 1.42,
});

// Auto-update mDNS hostname when device name changes
watch(
  () => editingDevice.name,
  (newName) => {
    // Only auto-update if current host is an mDNS name
    if (!editingDevice.host?.endsWith('.local')) return;
    if (!newName) return;
    editingDevice.host = deviceNameToHostname(newName) + '.local';
  }
);

const orientationOptions = computed(() =>
  panelOrientationOptions(editingDevice.width, editingDevice.height)
);

// Quiet-hours window (minutes since midnight) for the schedule preview.
const sleepPreviewWindow = computed(() => ({
  enabled: deviceConfig.sleep_schedule_enabled,
  start: hhmmToMinutes(deviceConfig.sleep_start_time),
  end: hhmmToMinutes(deviceConfig.sleep_end_time),
}));

// The generation is the edit dialog's opening this load is for; a reply
// after the dialog reopened is dropped.
const loadDeviceConfig = async (
  deviceId: number,
  generation = editLoadGeneration
) => {
  if (generation !== editLoadGeneration) return;
  // The form holds the previous frame's settings until this one's are read
  deviceConfigState.value = 'loading';
  deviceSupportsHaUrl.value = false;
  deviceSupportsBtWake.value = false;
  try {
    const data = await getDeviceConfig(deviceId);
    if (generation !== editLoadGeneration) return;
    const parse = parseStoredJSON;

    // Config
    const cfg = parse(data.config);
    saveDue.value = data.undelivered
      ? "The frame doesn't have all of these settings yet. Save sends them again."
      : '';
    serverUrls.value = Array.isArray(data.server_urls) ? data.server_urls : [];
    // Update device name from device config if available
    if (cfg.device_name) {
      editingDevice.name = cfg.device_name;
    }
    const schedules = schedulesFromConfig(cfg);
    Object.assign(deviceConfig, {
      auto_rotate: cfg.auto_rotate ?? false,
      // Prefer rotate_schedules, then rotate_cron; fall back to a legacy
      // rotate_interval (older firmware) so the schedule still shows
      // correctly, else the default.
      rotate_schedules:
        schedules && schedules.length
          ? schedules
          : schedulesFromCron(
              Array.isArray(cfg.rotate_cron) && cfg.rotate_cron.length
                ? cfg.rotate_cron
                : typeof cfg.rotate_interval === 'number'
                  ? [intervalToCron(cfg.rotate_interval)]
                  : ['0 */12 *']
            ),
      rotation_mode: cfg.rotation_mode ?? 'storage',
      image_url: cfg.image_url ?? '',
      save_downloaded_images: cfg.save_downloaded_images ?? true,
    });
    // Old firmware reports rotate_interval and no rotate_cron; a config this
    // server saved for newer firmware has only rotate_schedules.
    deviceSupportsSchedules.value = schedules !== null;
    deviceSupportsCron.value =
      Array.isArray(cfg.rotate_cron) || deviceSupportsSchedules.value;
    // Shown, never pushed back: the frame switches modes itself
    deviceOnHotspot.value = cfg.wifi_mode === 'hotspot';

    // Prefer the device's persisted `source` field. Fall back to parsing the
    // image_url for back-compat with devices configured before `source` existed.
    if (editingDevice.source) {
      useThisServer.value = true;
      deviceSourceKey.value = deviceSourceKeyFor(
        editingDevice.source,
        editingDevice.image_connection_id
      );
    } else {
      // Not the last frame's: a frame without one starts on the gallery
      deviceSourceKey.value = 'gallery';
      // Detect if image_url points to this server
      const imgUrl = cfg.image_url || '';
      let isThisServer = false;
      if (imgUrl.includes('/image')) {
        try {
          const imgHost = new URL(imgUrl).hostname;
          const serverHost = window.location.hostname;
          isThisServer = imgHost === serverHost;
        } catch {
          isThisServer = false;
        }
      }
      useThisServer.value = isThisServer;
      if (isThisServer) {
        const match = imgUrl.match(/\/image\/([^/?]+)/);
        if (match) {
          deviceSourceKey.value = deviceSourceKeyFor(match[1], null);
        }
      }
    }

    Object.assign(deviceConfig, {
      sleep_schedule_enabled: cfg.sleep_schedule_enabled ?? false,
      display_orientation:
        cfg.display_orientation ?? deviceConfig.display_orientation,
      // Left out of what is saved if the frame has not said
      display_rotation_deg: cfg.display_rotation_deg,
      auto_update: cfg.auto_update === true,
      ha_url: cfg.ha_url ?? '',
      status_url: cfg.status_url ?? null,
      deep_sleep_enabled: cfg.deep_sleep_enabled ?? true,
      bt_wake_enabled: cfg.bt_wake_enabled === true,
      low_battery_indicator: cfg.low_battery_indicator ?? true,
      low_battery_threshold: cfg.low_battery_threshold ?? 10,
      openai_api_key: cfg.openai_api_key ?? '',
      google_api_key: cfg.google_api_key ?? '',
    });
    statusUrlRead = cfg.status_url ?? '';
    deviceSupportsAutoUpdate.value = 'auto_update' in cfg;
    deviceSupportsHaUrl.value = 'ha_url' in cfg;
    deviceSupportsBtWake.value = 'bt_wake_enabled' in cfg;
    const startMin = cfg.sleep_schedule_start ?? 1380;
    deviceConfig.sleep_start_time = minutesToHHMM(startMin);
    const endMin = cfg.sleep_schedule_end ?? 420;
    deviceConfig.sleep_end_time = minutesToHHMM(endMin);

    // The frame's POSIX TZ rule, verbatim. Whatever it is -- a fixed offset,
    // a DST rule, something typed by hand -- it goes back unchanged on save.
    deviceConfig.timezone =
      typeof cfg.timezone === 'string' && cfg.timezone !== ''
        ? cfg.timezone
        : DEFAULT_TZ_RULE;
    tzPicked.value = null;
    tzRuleOpened.value = tzChoice.value.kind !== 'zone';

    // One without schedules is given this server's address by a save
    if (
      !deviceSupportsSchedules.value &&
      serverSource.value &&
      deviceConfig.image_url !== getImageUrl()
    ) {
      saveDue.value ||= `Save to have the frame fetch from ${getImageUrl()}.`;
    }

    // Processing settings
    const proc = parse(data.processing_settings);
    Object.assign(deviceProcessing, {
      exposure: proc.exposure ?? 1.0,
      saturation: proc.saturation ?? 1.0,
      toneMode: proc.toneMode ?? 'contrast',
      contrast: proc.contrast ?? 1.0,
      strength: proc.strength ?? 0.5,
      shadowBoost: proc.shadowBoost ?? 0.0,
      highlightCompress: proc.highlightCompress ?? 0.0,
      midpoint: proc.midpoint ?? 0.5,
      colorMethod: proc.colorMethod ?? 'rgb',
      ditherAlgorithm: proc.ditherAlgorithm ?? 'floyd-steinberg',
      compressDynamicRange: proc.compressDynamicRange ?? true,
    });
    if (Object.keys(proc).length === 0 && isGrayscale.value) {
      // New grayscale frame (no saved settings): default to the grayscale preset.
      applyProcessingPreset('grayscale');
      saveDue.value ||= 'Save to use the settings shown for this panel.';
    }
    // Layout fields are initialized on EVERY load -- even when the device has
    // no stored processing settings -- falling back to the legacy server-side
    // fields; otherwise values linger from the previously edited device.
    deviceProcessing.scaleMode =
      proc.scaleMode ?? (editingDevice.display_mode || 'cover');
    deviceProcessing.backgroundColor =
      proc.backgroundColor ?? (editingDevice.background_color || 'white');
    detectProcessingPreset();

    // Color palette
    const pal = parse(data.color_palette);
    paletteKnown = !!editingDevice.display_type || Object.keys(pal).length > 0;
    Object.assign(devicePalette, defaultPalette());
    for (const color of paletteColors.value) {
      if (pal[color]) {
        devicePalette[color] = {
          r: pal[color].r ?? 0,
          g: pal[color].g ?? 0,
          b: pal[color].b ?? 0,
        };
      }
    }

    // Grayscale calibration shares the color_palette payload: a calibrated GC16
    // panel stores just { black_y, white_y }. Fall back to GC16 defaults so the
    // inputs always bind to a number. Round to 3 digits -- the firmware stores Y
    // as a float32, so a saved 0.90 round-trips as 0.899999976...
    const round3 = (v: number) => Math.round(v * 1000) / 1000;
    grayscaleCal.black_y = round3(
      typeof pal.black_y === 'number' ? pal.black_y : 0.009
    );
    grayscaleCal.white_y = round3(
      typeof pal.white_y === 'number' ? pal.white_y : 0.65
    );
    grayscaleCal.gamma = round3(
      typeof pal.gamma === 'number' ? pal.gamma : 1.42
    );
    deviceConfigState.value = 'ready';
  } catch {
    // A frame with no config saved yet isn't an error: it reads as defaults
    if (generation === editLoadGeneration) deviceConfigState.value = 'failed';
  }
};

// What a save stores, compared with what was loaded: Save works on a change.
// Empty, missing and off are the same to the server; an angle of 0 isn't.
// On a page they aren't: an empty setting there replaces the page's own
const spotsText = (setups: Record<number, Spots>, page?: number | null) =>
  JSON.stringify(setups[page ?? 0]);
const formText = (value: unknown) =>
  JSON.stringify(value, (_, v) => (v === 0 ? v : v || undefined));
const albumsText = (idsOf: (source: string) => number[] | undefined) =>
  formText(
    ORDERED_SOURCES.map((source) =>
      [...(idsOf(source) || [])].sort((a, b) => a - b)
    )
  );
// Only what goes with its source: the rest is remembered, not saved
const bindingForm = (b: ScheduleBindingDraft) => {
  const source = scheduleSourceOf(b.key);
  return {
    key: b.key,
    ...(ORDERED_SOURCES.includes(source) && {
      rotation_order: b.rotation_order,
      collage: b.collage,
      album_ids: b.album_ids && [...b.album_ids].sort((x, y) => x - y),
    }),
    ...(source === 'ai_generation' && { ai: b.ai }),
    ...(source === 'url_proxy' && { addresses: b.addresses }),
    ...(source === 'page' && {
      page_id: b.page_id,
      spots: spotsText(b.setups, b.page_id),
    }),
  };
};
const deviceForm = (device: Partial<Device> = editingDevice) => {
  const { rotate_schedules, image_url, ...config } = deviceConfig;
  return {
    device: formText([
      editingDevice.name,
      device.host,
      device.enable_collage,
      device.show_date,
      device.show_photo_date,
      device.show_weather,
      device.weather_lat,
      device.weather_lon,
      device.ai_provider,
      device.ai_model,
      device.ai_prompt,
      device.layout || 'photo_overlay',
      device.show_calendar,
      device.calendar_id,
      device.calendar_connection_id || calendarAccounts.value[0]?.id,
      device.date_format,
      device.max_calendar_events,
      device.rotation_order,
      deviceAddresses.value.trim(),
    ]),
    config: formText([
      config,
      deviceSupportsSchedules.value
        ? null
        : [
            image_url,
            useThisServer.value,
            deviceSourceKey.value,
            deviceSourceKey.value === 'page' && [
              device.page_id,
              spotsText(deviceSetups.value, device.page_id),
            ],
          ],
      deviceProcessing,
      devicePalette,
      grayscaleCal,
    ]),
    schedules: formText(
      (rotate_schedules as ScheduleItem[]).map(({ raw, binding, ...s }) => [
        s,
        scheduleFromServer({ ...s, raw, binding }) && bindingForm(binding),
      ])
    ),
    albums: albumsText((source) => frameAlbumIds[source]?.value),
  };
};
const loadedForm = ref<ReturnType<typeof deviceForm> | null>(null);
// Something to save that isn't a change here: settings the frame never got, or
// defaults the server doesn't have
const saveDue = ref('');
const deviceNeedsSave = computed(() => {
  const loaded = loadedForm.value;
  if (!loaded) return false;
  if (saveDue.value || deviceHttpPassword.value) return true;
  const form = deviceForm();
  return (Object.keys(loaded) as (keyof typeof form)[]).some(
    (part) => form[part] !== loaded[part]
  );
});
const saveNote = computed(() => {
  if (isAddingDevice.value || !loadedForm.value) return '';
  return deviceNeedsSave.value ? saveDue.value : 'No changes to save';
});

const reloadEditedDevice = async () => {
  const device = availableDevices.value.find((d) => d.id === editingDevice.id);
  if (device) await editDevice(device);
};

// From a page to where a frame has what it shows
const openRotation = async (id: number) => {
  if (id !== openFrame.value && !(await discardView())) return;
  const find = () => availableDevices.value.find((d) => d.id === id);
  // Added elsewhere since
  if (!find()) await loadDevices();
  activeMainTab.value = 'frames';
  openFrame.value = find()?.id;
};

const wakingDevice = ref<number | null>(null);
const wake = async (device: Device) => {
  if (wakingDevice.value !== null) return;
  wakingDevice.value = device.id;
  try {
    await wakeDevice(device.id);
    showMessage(`Wake signal sent to ${device.name}`);
  } catch (e: any) {
    showMessage(e.response?.data?.error || 'Bluetooth wake failed', true);
  } finally {
    wakingDevice.value = null;
  }
};

const syncFromDevice = async () => {
  // Not while the schedules' sources load: they would be marked ready early
  if (!editingDevice.id || !scheduleSourcesReady.value) return;
  syncingFromDevice.value = true;
  // Once the schedules are read again they wait for their sources
  let reread = false;
  scheduleSourcesReady.value = false;
  // Dropped if the dialog is closed and opened again meanwhile
  const generation = editLoadGeneration;
  const stale = () => generation !== editLoadGeneration;
  try {
    await refreshDevice(editingDevice.id);
    await loadDevices();
    if (stale()) return;
    // Re-load the updated device into the dialog
    const updated = availableDevices.value.find(
      (d: Device) => d.id === editingDevice.id
    );
    if (updated) {
      Object.assign(editingDevice, updated);
      takeSetups(updated);
    }
    deviceAddresses.value = (editingDevice.image_urls || []).join('\n');
    // Reload device config to reflect synced values, and the schedules'
    // photo sources, which a save would otherwise clear
    reread = true;
    await loadDeviceConfig(editingDevice.id!, generation);
    const read = deviceForm(updated);
    if (stale() || deviceConfigState.value !== 'ready') return;
    await loadScheduleBindings(editingDevice as Device, generation);
    await frameAlbumsLoaded;
    if (stale()) return;
    prefillUnboundSchedules();
    // The frame's albums aren't read again: a change to them is still unsaved
    loadedForm.value = {
      ...read,
      schedules: deviceForm().schedules,
      ...(loadedForm.value && { albums: loadedForm.value.albums }),
    };
    reread = false;
    showMessage('Settings synced from the frame');
  } catch (e: any) {
    // Another opening's dialog is on screen now
    if (stale()) return;
    if (isFrameAuthRefusal(e)) {
      // The frame wants its password: show the refusal, ask, and sync again
      // once the password is in.
      syncingFromDevice.value = false;
      if (!reread && !stale()) scheduleSourcesReady.value = true;
      await reflectFrameRefusal(editingDevice.id);
      if ((await promptForEditingDevice()).saved) await syncFromDevice();
      return;
    }
    showMessage(
      'Failed to sync: ' + (e.response?.data?.error || e.message),
      true
    );
  } finally {
    syncingFromDevice.value = false;
    if (!reread && !stale()) scheduleSourcesReady.value = true;
  }
};

const layoutSettings = computed<LayoutSettings>(() => ({
  width: editingDevice.width || 0,
  height: editingDevice.height || 0,
  orientation:
    deviceConfig.display_orientation || editingDevice.orientation || '',
  layout: editingDevice.layout,
  display_mode: deviceProcessing.scaleMode,
  background_color: deviceProcessing.backgroundColor,
  show_date: editingDevice.show_date,
  show_photo_date: editingDevice.show_photo_date,
  date_format: editingDevice.date_format,
  show_weather: editingDevice.show_weather,
  show_calendar: editingDevice.show_calendar,
  max_calendar_events: editingDevice.max_calendar_events,
  display_type: editingDevice.display_type,
}));

// What a page is previewed on, and what a first setup of one starts with
const framePanel = computed<LayoutSettings>(() => ({
  width: editingDevice.width || 800,
  height: editingDevice.height || 480,
  orientation: layoutSettings.value.orientation,
  display_mode: deviceProcessing.scaleMode,
  display_type: editingDevice.display_type,
}));
const pageData = computed<FrameData>(() => {
  const account =
    editingDevice.calendar_connection_id || calendarAccounts.value[0]?.id;
  return {
    place: knownPlace([editingDevice, ...availableDevices.value]),
    ...(calendarAccounts.value.some((c) => c.id === account) && {
      calendar: {
        id: editingDevice.calendar_id || '',
        connection_id: account!,
      },
    }),
    ...(overlayLeft.value && {
      had: [
        ...(editingDevice.show_date ? ['core/date'] : []),
        ...(editingDevice.show_photo_date ? ['core/photo-date'] : []),
        ...(editingDevice.show_weather ? ['core/weather'] : []),
        ...(editingDevice.show_calendar ? ['core/calendar'] : []),
      ],
    }),
  };
});

// The gallery follows the open source. One that is not (or no longer) known
// leads back to them all once the connections have loaded.
let appliedSource = '';
const applySource = () => {
  const conn = activeConnection.value;
  if (!sourceKey.value) appliedSource = '';
  if (activeConnectionId.value != null && !conn) {
    if (connectionsStore.loaded) sourceKey.value = '';
    return;
  }
  const key = sourceKey.value;
  if (!key || key === appliedSource) return;
  appliedSource = key;
  if (conn) {
    galleryStore.setSource(
      conn.source as
        | 'immich'
        | 'nextcloud_memories'
        | 'synology_photos'
        | 'google_photos',
      conn.id
    );
  } else if (key === 'gallery') {
    galleryStore.setSource('gallery');
  }
};
watch(
  [sourceKey, activeConnection, () => connectionsStore.loaded],
  applySource,
  { immediate: true }
);

// Devices State
const availableDevices = ref<Device[]>([]);
const devicesLoaded = ref(false);
const devicesFailed = ref(false);

const isAddingDevice = ref(false);

const openAddDeviceDialog = () => {
  editLoadGeneration++; // What is still read of another frame isn't for this one
  deviceAddresses.value = '';
  Object.assign(editingDevice, {
    id: undefined,
    name: '',
    host: '',
    width: 0,
    height: 0,
    orientation: '',
    enable_collage: false,
    show_date: false,
    show_photo_date: false,
    show_weather: false,
    weather_lat: null,
    weather_lon: null,
    ai_provider: '',
    ai_model: '',
    ai_prompt: '',
    layout: 'photo_overlay',
    display_mode: 'cover',
    background_color: 'white',
    show_calendar: false,
    calendar_id: '',
    calendar_connection_id: null,
    date_format: '',
    max_calendar_events: 0,
    rotation_order: 'random',
    source: '',
    page_id: null,
  });
  Object.assign(deviceConfig, {
    auto_rotate: false,
    rotate_schedules: schedulesFromCron(['0 */12 *']),
    rotation_mode: 'storage',
    image_url: '',
    save_downloaded_images: true,
    sleep_schedule_enabled: false,
    sleep_start_time: '23:00',
    sleep_end_time: '07:00',
    display_orientation: 'landscape',
    timezone: DEFAULT_TZ_RULE,
    deep_sleep_enabled: true,
    bt_wake_enabled: false,
    low_battery_indicator: true,
    low_battery_threshold: 10,
    ha_url: '',
    status_url: null,
  });
  statusUrlRead = '';
  // Until this frame's own is read: an empty one would clear it
  deviceSupportsHaUrl.value = false;
  deviceSupportsBtWake.value = false;
  tzPicked.value = null;
  tzRuleOpened.value = false;
  // The Picture style selects bind to deviceProcessing; without a reset
  // they would carry the previously edited device's layout into the dialog
  deviceProcessing.scaleMode = 'cover';
  deviceProcessing.backgroundColor = 'white';
  isAddingDevice.value = true;
  deviceNeedsPassword.value = false;
  deviceHttpPassword.value = '';
  deviceDialogTab.value = 'general';
  showEditDeviceDialog.value = true;
};

const editDevice = async (device: Device) => {
  // Never carry a half-typed password over from another device's dialog.
  deviceHttpPassword.value = '';
  framePasswordGeneration++;
  resetFramePasswordState();
  deviceDialogTab.value = 'general';
  isAddingDevice.value = false;
  showEditDeviceDialog.value = true;
  await readFrame(device);
};

// Loads what the dialog and the frame's own view show and change
const readFrame = async (device: Device) => {
  Object.assign(editingDevice, device);
  deviceAddresses.value = (device.image_urls || []).join('\n');
  editingDeviceSavedHost.value = device.host || '';
  if (!editingDevice.background_color) {
    editingDevice.background_color = 'white';
  }
  // Initialize display_orientation from device's orientation
  deviceConfig.display_orientation = device.orientation || 'landscape';
  viewedAs = shownBy(device);
  frameAlbumsUnread.value = new Set();
  scheduleSourcesReady.value = false;
  loadedForm.value = null;
  editingDevice.page_id = device.page_id ?? null;
  takeSetups(device);
  photosBefore.value = undefined;
  void pagesStore.fetch();
  const generation = ++editLoadGeneration;
  deviceConfigState.value = 'loading';
  deviceGalleryAlbumIds.value = [];
  deviceImmichAlbumIds.value = [];
  deviceNextcloudAlbumIds.value = [];
  deviceSynologyAlbumIds.value = [];
  deviceUnsplashAlbumIds.value = [];
  devicePexelsAlbumIds.value = [];
  // The connections first: the source dropdown names them, so the device's
  // binding can only be shown once they are known (best-effort).
  if (!connectionsStore.loaded) {
    try {
      await connectionsStore.fetch();
    } catch (e) {
      // Non-fatal
    }
  }
  // Load device remote config
  await loadDeviceConfig(device.id, generation);
  // Right away: the form can be edited while the rest loads
  const read = deviceForm(device);
  const readAlbums: Record<string, number[]> = {};
  await loadScheduleBindings(device, generation);
  if (generation !== editLoadGeneration) return;
  // Load the synced albums of every connection plus this device's bindings
  // (best-effort).
  const connectionBindings: [
    string,
    typeof deviceImmichAlbumIds,
    typeof deviceImmichSyncedAlbums,
  ][] = [
    ['gallery', deviceGalleryAlbumIds, deviceGallerySyncedAlbums],
    ['immich', deviceImmichAlbumIds, deviceImmichSyncedAlbums],
    [
      'nextcloud_memories',
      deviceNextcloudAlbumIds,
      deviceNextcloudSyncedAlbums,
    ],
    ['synology_photos', deviceSynologyAlbumIds, deviceSynologySyncedAlbums],
    ['unsplash', deviceUnsplashAlbumIds, deviceUnsplashSyncedAlbums],
    ['pexels', devicePexelsAlbumIds, devicePexelsSyncedAlbums],
  ];
  frameAlbumsLoaded = Promise.all(
    connectionBindings.map(async ([source, ids, synced]) => {
      // The gallery has albums without connections.
      if (source !== 'gallery' && !hasConnections(source)) return;
      try {
        // All albums, not only the synced ones: a frame may still be
        // limited to an album that was later unticked (before that was
        // refused), and the picker has to show it so it can be unticked.
        const albums = await api.get(`/albums?source=${source}`);
        // The catalog and the selection are shown together: the pickers
        // aren't editable before the selection is in
        let selected: number[] | null = null;
        try {
          const res = await api.get(
            `/devices/${device.id}/albums?source=${source}`
          );
          selected = res.data?.album_ids || [];
        } catch {
          selected = null;
        }
        if (generation !== editLoadGeneration) return;
        synced.value = albums.data || [];
        if (selected) ids.value = readAlbums[source] = selected;
        else frameAlbumsUnread.value.add(source);
      } catch (e) {
        // Non-fatal: leave bindings empty
        if (generation === editLoadGeneration)
          frameAlbumsUnread.value.add(source);
      }
    })
  ).then(() => {});
  await frameAlbumsLoaded;
  if (generation !== editLoadGeneration) return;
  prefillUnboundSchedules();
  loadedForm.value = {
    ...read,
    schedules: deviceForm().schedules,
    albums: albumsText((source) => readAlbums[source]),
  };
  viewSaved.value = (deviceConfig.rotate_schedules as ScheduleItem[]).map((s) =>
    formText(bindingForm(s.binding))
  );
  scheduleSourcesReady.value = true;
};

// --- A frame's own view ---
const openDevice = computed(() =>
  availableDevices.value.find((d) => d.id === openFrame.value)
);
// What the server has for the frame, to notice a change made elsewhere
const shownBy = (d: Device) =>
  JSON.stringify([
    d.source,
    d.image_connection_id,
    d.page_id,
    d.orientation,
    d.schedule_bindings,
    d.page_setups,
  ]);
let viewedAs = '';
const viewState = computed(() =>
  deviceConfigState.value === 'failed'
    ? 'failed'
    : deviceConfigState.value === 'ready' &&
        scheduleSourcesReady.value &&
        editingDevice.id === openFrame.value
      ? 'ready'
      : 'loading'
);
// The schedule chosen, or else the first that shows pictures of this server
const viewChosen = ref<number>();
const viewIndex = computed({
  get: () => {
    const all = deviceConfig.rotate_schedules as ScheduleItem[];
    if (viewChosen.value !== undefined && all[viewChosen.value]) {
      return viewChosen.value;
    }
    return Math.max(0, all.findIndex(scheduleFromServer));
  },
  set: (i) => (viewChosen.value = i),
});
const viewed = computed(
  () =>
    (deviceConfig.rotate_schedules as ScheduleItem[])[viewIndex.value] as
      | ScheduleItem
      | undefined
);
const viewServed = computed(
  () => !!viewed.value?.id && scheduleFromServer(viewed.value)
);
const viewSchedules = computed(() =>
  // Older firmware shows the same in all of them
  (deviceConfig.rotate_schedules as ScheduleItem[])
    .slice(0, deviceSupportsSchedules.value ? undefined : 1)
    .map((s) => ({
      when: describeCard(cardFromSchedule(s.cron)),
      shows: scheduleFromServer(s)
        ? scheduleBindingLabel(s.binding) || 'This server'
        : s.source === 'url'
          ? 'URL'
          : 'Frame storage',
    }))
);
const viewNote = computed(() => {
  const who = viewSchedules.value.length > 1 ? 'This schedule' : 'This frame';
  if (!deviceSupportsSchedules.value && serverSource.value) {
    return `${who} shows ${scheduleBindingLabel({
      ...emptyBinding(),
      key: deviceSourceKey.value,
      page_id: editingDevice.page_id ?? null,
    })}.`;
  }
  const from = deviceSupportsSchedules.value
    ? viewed.value?.source
    : deviceConfig.rotation_mode;
  return from === 'url'
    ? `${who} gets its pictures from another address, not from this server.`
    : `${who} shows pictures from its own storage, not from this server.`;
});
const viewSource = computed(() =>
  viewServed.value
    ? scheduleSourceOf(viewed.value!.binding.key)
    : !deviceSupportsSchedules.value && serverSource.value
      ? selectedSource.value
      : ''
);
// The photos it picks from, or a page does for its first photo
const viewPhotos = computed<PhotoChoice | undefined>(() => {
  const b = viewServed.value ? viewed.value!.binding : undefined;
  let choice: PhotoChoice | undefined;
  if (viewSource.value === 'page') {
    const id = b ? b.page_id : editingDevice.page_id;
    const page = pagesStore.byId(id ?? null);
    const { widgets, layouts } = pagesStore;
    const spots = (b?.setups ?? deviceSetups.value)[id ?? 0] ?? {};
    const items = page ? onPage(page, spots, widgets, layouts) : [];
    const photo =
      items.find((i) => i.zone === 'photo') ??
      items.find((i) => i.widget === PHOTO);
    choice = photo && dataOn([photo], widgets).photos;
  } else if (b) {
    // Not all of them where the selection is not known
    if (b.album_ids === null) return undefined;
    choice = photoChoiceOf(b, viewSource.value);
  } else if (viewSource.value && !albumsUnread(viewSource.value)) {
    choice = photosOf(deviceSourceKey.value);
  }
  if (!choice || !ORDERED_SOURCES.includes(choice.source)) return undefined;
  if (frameAlbumsUnread.value.has(choice.source)) return choice;
  // Without those remembered for another account
  const key = deviceSourceKeyFor(choice.source, choice.connection_id);
  const album_ids = choice.album_ids ?? [];
  const listed = scheduleAlbumOptions(key, album_ids).map((a) => a.id);
  return {
    ...choice,
    album_ids: album_ids.filter((id) => listed.includes(id)),
  };
});

const viewSaved = ref<string[]>([]);
// Of any of its schedules, each with its place among them
const viewChanged = computed(() =>
  viewState.value !== 'ready'
    ? []
    : (deviceConfig.rotate_schedules as ScheduleItem[])
        .map((schedule, index) => ({
          schedule,
          index,
          form: formText(bindingForm(schedule.binding)),
        }))
        .filter(
          ({ schedule, index, form }) =>
            !!schedule.id &&
            scheduleFromServer(schedule) &&
            form !== viewSaved.value[index]
        )
);
const bindingComplete = ({ id, binding }: ScheduleItem) =>
  scheduleBindingReady(binding) &&
  !(
    ORDERED_SOURCES.includes(scheduleSourceOf(binding.key)) &&
    binding.album_ids === null &&
    !loadedScheduleBindings.has(id)
  );
// Not with the one looked at half done. Another is shown when saving.
const viewReady = computed(
  () =>
    viewChanged.value.length > 0 &&
    !viewChanged.value.some(
      ({ schedule, index }) =>
        index === viewIndex.value && !bindingComplete(schedule)
    )
);
const savingView = ref(false);
const saveView = async () => {
  const device = openDevice.value;
  if (!device || savingView.value) return;
  const changed = viewChanged.value;
  const missing = changed.find(({ schedule }) => !bindingComplete(schedule));
  if (missing) {
    viewIndex.value = missing.index;
    showMessage('This schedule is missing something to show', true);
    return;
  }
  savingView.value = true;
  try {
    for (const { schedule, index, form } of changed) {
      if (!(await saveScheduleBindings(device.id, schedule.id))) return;
      if (openFrame.value === device.id) viewSaved.value[index] = form;
    }
    showMessage(`${device.name} shows it from its next picture on`);
    await loadDevices();
    const now = openDevice.value;
    if (now?.id === device.id) viewedAs = shownBy(now);
  } finally {
    savingView.value = false;
  }
};
// Of any of its schedules. What the dialog changed stays in the dialog.
const viewUnsaved = () =>
  !!openFrame.value &&
  !showEditDeviceDialog.value &&
  viewState.value === 'ready' &&
  (deviceConfig.rotate_schedules as ScheduleItem[]).some(
    (s, i) => formText(bindingForm(s.binding)) !== viewSaved.value[i]
  );
const discardView = async () =>
  !viewUnsaved() ||
  (await confirmDialog.value.open(
    'What you changed here has not been saved.',
    'Discard your changes?'
  ));
const closeView = async () => {
  if (await discardView()) openFrame.value = undefined;
};
// Its settings are read again for the dialog
const editShown = async () => {
  const device = openDevice.value;
  if (!device || !(await discardView())) return;
  const opened = editDevice(device);
  deviceDialogTab.value = viewServed.value ? 'general' : 'autoRotate';
  await opened;
};
watch(
  [openFrame, devicesLoaded],
  ([id], [before]) => {
    if (id !== before) viewChosen.value = undefined;
    if (!id || !devicesLoaded.value) return;
    if (!openDevice.value)
      openFrame.value = undefined; // Removed since
    // The dialog has the settings of a frame in the same place: once it closes
    else if (!showEditDeviceDialog.value) void readFrame(openDevice.value);
  },
  { immediate: true }
);
watch(availableDevices, () => {
  const device = openDevice.value;
  if (openFrame.value && !device) openFrame.value = undefined;
  if (
    !device ||
    showEditDeviceDialog.value ||
    viewState.value === 'loading' ||
    savingView.value ||
    shownBy(device) === viewedAs ||
    viewUnsaved()
  ) {
    return;
  }
  void readFrame(device);
});

const saveDevice = async () => {
  if (!isAddingDevice.value && deviceConfigState.value !== 'ready') {
    showMessage("This frame's settings haven't loaded", true);
    return;
  }
  if (editingDevice.id && !scheduleSourcesReady.value) {
    showMessage("Still loading the schedules' photo sources", true);
    return;
  }
  if (!editingDevice.host) {
    showMessage('Host is required', true);
    return;
  }
  const urlProblem = statusUrlRule(deviceConfig.status_url);
  if (urlProblem !== true) {
    showMessage(`Status update URL: ${urlProblem}`, true);
    return;
  }
  // The frame would truncate or misapply the rule without a word (#128).
  if (tzProblem.value !== null) {
    showMessage(`Time zone: ${tzProblem.value}`, true);
    return;
  }
  savingDeviceConfig.value = true;
  // Set when the frame refused the direct config push: the prompt for its
  // password waits until the dialog is closed.
  let pushRefused = false;
  const savedId = editingDevice.id;
  try {
    if (isAddingDevice.value) {
      const newDevice = await addDevice({
        host: editingDevice.host!,
        enable_collage: editingDevice.enable_collage!,
        show_date: editingDevice.show_date!,
        show_photo_date: editingDevice.show_photo_date || false,
        show_weather: editingDevice.show_weather!,
        weather_lat: editingDevice.weather_lat || 0,
        weather_lon: editingDevice.weather_lon || 0,
        layout: editingDevice.layout || 'photo_overlay',
        display_mode: deviceProcessing.scaleMode || 'cover',
        show_calendar: editingDevice.show_calendar || false,
        calendar_id: editingDevice.calendar_id || '',
        calendar_connection_id: editingDevice.calendar_connection_id || null,
        date_format: editingDevice.date_format || '',
        max_calendar_events: editingDevice.max_calendar_events || 0,
        http_password: deviceHttpPassword.value || undefined,
      });
      deviceHttpPassword.value = '';
      await loadDevices();
      showMessage('Frame added, with its settings.');
      // Re-open in edit mode with fetched config
      const added = availableDevices.value.find(
        (d: Device) => d.id === newDevice.id
      );
      if (added) {
        savingDeviceConfig.value = false;
        await editDevice(added);
        return;
      }
    } else {
      if (!editingDevice.id) return;
      // Per-device source: stored on the device record when this server is the
      // URL image source; empty otherwise.
      // A frame with schedules sets its sources per schedule: its own one is
      // only what unbound schedules are served, and the server clears it once
      // none fetches from here
      const keepSource = deviceSupportsSchedules.value;
      const deviceSource = keepSource
        ? editingDevice.source || ''
        : serverSource.value
          ? selectedSource.value
          : '';
      const deviceConnection = keepSource
        ? (editingDevice.image_connection_id ?? null)
        : deviceSource
          ? selectedConnectionId.value
          : null;

      const ownAddresses = !keepSource && deviceSource === 'url_proxy';
      const ownPage = !keepSource && deviceSource === 'page';
      if (ownPage && !editingDevice.page_id) {
        showMessage('Choose a page', true);
        return;
      }
      const spots = ownPage
        ? changedSpots('', editingDevice.page_id, deviceSetups.value)
        : undefined;
      if (spots && !pageReady(editingDevice.page_id!, deviceSetups.value)) {
        showMessage('Something on the page is still to be chosen', true);
        return;
      }
      if (ownAddresses && addressProblem(deviceAddresses.value)) {
        showMessage(
          `Web addresses: ${addressProblem(deviceAddresses.value)}`,
          true
        );
        return;
      }

      // Save device remote config (config + processing + palette)
      const [startH, startM] = deviceConfig.sleep_start_time
        .split(':')
        .map(Number);
      const [endH, endM] = deviceConfig.sleep_end_time.split(':').map(Number);

      // Compute image URL: this server's if it is the source.
      // getImageUrl() targets the direct add-on port, so the URL works when
      // the ESP32 reaches the server straight (ingress port 8123 cannot serve
      // /image/*).
      let imageUrl = deviceConfig.image_url;
      if (useThisServer.value && deviceUsesUrl.value) {
        imageUrl = getImageUrl();
      }

      // Reconcile the schedule with firmware capability.
      // - New firmware: send rotate_cron only. It ignores rotate_interval
      //   next to rotate_cron and never reports it, so sending one would
      //   make every save differ from the frame's stored settings.
      // - Old firmware: it only understands rotate_interval and silently
      //   ignores rotate_cron. Send interval-only so we don't store a phantom
      //   cron the device isn't running; refuse a schedule that can't be
      //   reduced to an interval instead of losing the edit.
      // The device rejects the whole config request on any invalid rule or a
      // set over the 7-rule budget — refuse to save one it won't accept.
      const schedules: ScheduleItem[] = deviceConfig.rotate_schedules || [];
      const cronRules = flattenCron(schedules);
      if (
        cronRules.length < 1 ||
        cronRules.length > 7 ||
        !cronRules.every((r: string) => isValidCron(r)) ||
        !schedules.every(scheduleValid)
      ) {
        showMessage(
          'The rotation schedule is invalid (a rule is malformed or there are ' +
            'more than 7 rules). Fix it before saving.',
          true
        );
        return;
      }
      // Checked before anything is saved, so the frame never gets the
      // schedule without its albums
      if (unresolvedCopiedAlbums()) {
        showMessage(
          "A schedule's albums couldn't be loaded. Choose its albums and " +
            'save again.',
          true
        );
        return;
      }
      const legacyInterval = cronToInterval(cronRules);
      if (!deviceSupportsCron.value && legacyInterval === null) {
        showMessage(
          "This frame's firmware only supports a simple repeating interval. " +
            'Update the firmware to use day-of-week or specific-time schedules.',
          true
        );
        return;
      }
      const framed = schedulesForFrame(schedules);
      const rotateFields = deviceSupportsSchedules.value
        ? { rotate_schedules: framed }
        : deviceSupportsCron.value
          ? { rotate_cron: cronRules }
          : { rotate_interval: legacyInterval };

      // Quiet hours only exist on pre-cron firmware; cron firmware bounds the
      // active hours in the rules instead, so don't send these to it.
      const sleepFields = deviceSupportsCron.value
        ? {}
        : {
            sleep_schedule_enabled: deviceConfig.sleep_schedule_enabled,
            sleep_schedule_start: startH * 60 + startM,
            sleep_schedule_end: endH * 60 + endM,
          };

      // Save server-side device fields, the host among them, before the
      // password: the server checks that against the saved host, so a host
      // typed alongside it is the one it is checked at.
      await updateDevice(
        editingDevice.id,
        editingDevice.name!,
        editingDevice.host!,
        deviceConfig.display_orientation || editingDevice.orientation!,
        editingDevice.enable_collage!,
        editingDevice.show_date!,
        editingDevice.show_photo_date || false,
        editingDevice.show_weather!,
        editingDevice.weather_lat || 0,
        editingDevice.weather_lon || 0,
        editingDevice.ai_provider || '',
        editingDevice.ai_model || '',
        editingDevice.ai_prompt || '',
        editingDevice.layout || 'photo_overlay',
        deviceProcessing.scaleMode || 'cover',
        editingDevice.show_calendar || false,
        editingDevice.calendar_id || '',
        editingDevice.date_format || '',
        deviceSource,
        deviceProcessing.backgroundColor || '',
        editingDevice.calendar_connection_id || null,
        deviceConnection,
        editingDevice.max_calendar_events || 0,
        editingDevice.rotation_order,
        ownAddresses ? addressesIn(deviceAddresses.value) : undefined,
        ownPage ? editingDevice.page_id : undefined,
        spots
      );

      // Write-only: only send when the field was filled in. Blank leaves any
      // stored password alone, matching how the frame treats a null. Done
      // after validation, so a rejected save does not change the credential,
      // after the host is saved, so it is checked at that host, and before
      // the config push, which has to authenticate with it. The server checks
      // it with the frame first: one the frame rejects stops the save here,
      // to be corrected, with the fields above saved and said so; one the
      // frame cannot confirm is kept, and noted with the outcome.
      let passwordNote = '';
      if (deviceHttpPassword.value !== '') {
        let stored;
        try {
          stored = await setDeviceHttpPassword(
            editingDevice.id!,
            deviceHttpPassword.value
          );
        } catch (e: unknown) {
          if (!isFrameAuthRefusal(e)) throw e;
          showMessage(
            'Frame password: ' +
              getApiError(e, 'the frame rejected it.') +
              ' The other settings were saved, but not sent to the frame. Fix the password and save again.',
            true
          );
          // The list shows the fields just saved, whatever the dialog does next.
          await loadDevices();
          return;
        }
        deviceHttpPassword.value = '';
        mirrorFramePasswordState(editingDevice.id!, stored);
        if (!stored.verified && stored.warning) {
          passwordNote = ' ' + stored.warning;
        }
      }

      const result = await updateDeviceConfig(editingDevice.id, {
        config: {
          device_name: editingDevice.name,
          auto_rotate: deviceConfig.auto_rotate,
          ...rotateFields,
          // A frame with schedules keeps these per schedule
          ...(deviceSupportsSchedules.value
            ? {}
            : {
                rotation_mode: deviceConfig.rotation_mode,
                image_url: imageUrl,
                save_downloaded_images: deviceConfig.save_downloaded_images,
              }),
          ...sleepFields,
          display_orientation: deviceConfig.display_orientation,
          display_rotation_deg: deviceConfig.display_rotation_deg,
          // Older firmware has no auto update setting; don't send it there
          ...(deviceSupportsAutoUpdate.value
            ? { auto_update: deviceConfig.auto_update }
            : {}),
          // Without the trailing slashes, as the frame stores it
          ...(deviceSupportsHaUrl.value
            ? { ha_url: (deviceConfig.ha_url || '').trim().replace(/\/+$/, '') }
            : {}),
          // Only a change: the server may have filled it in since it was read
          ...((deviceConfig.status_url ?? '').trim() !== statusUrlRead
            ? { status_url: (deviceConfig.status_url ?? '').trim() }
            : {}),
          timezone: deviceConfig.timezone,
          deep_sleep_enabled: deviceConfig.deep_sleep_enabled,
          ...(deviceSupportsBtWake.value
            ? { bt_wake_enabled: deviceConfig.bt_wake_enabled }
            : {}),
          low_battery_indicator: deviceConfig.low_battery_indicator,
          low_battery_threshold: deviceConfig.low_battery_threshold,
          openai_api_key: deviceConfig.openai_api_key,
          google_api_key: deviceConfig.google_api_key,
        },
        processing_settings: { ...deviceProcessing },
        // Grayscale panels are calibrated by two luminance endpoints;
        // color panels by the 6 named colors. Both ride the same color_palette
        // field, which the server stores and the device pulls via X-Config-Payload.
        // Panels that dither on-device have no palette: left out, it's not stored.
        // So are defaults for a frame that hasn't said yet which inks it has.
        color_palette:
          dithersOnDevice.value || paletteIsAGuess()
            ? undefined
            : isGrayscale.value
              ? {
                  black_y: grayscaleCal.black_y,
                  white_y: grayscaleCal.white_y,
                  gamma: grayscaleCal.gamma,
                }
              : withoutMissingInks(devicePalette, editingDevice.display_type),
      });

      // What was saved is the baseline a retry compares with, so a setting
      // changed back to its default is still sent
      if (deviceSupportsSchedules.value) {
        schedules.forEach((s, i) => (s.raw = { ...framed[i] }));
      }
      statusUrlRead = (deviceConfig.status_url ?? '').trim();
      paletteKnown ||= !paletteIsAGuess();

      // After the config, which drops the bindings of deleted schedules
      const bindingsSaved = await saveScheduleBindings(editingDevice.id);

      // Persist per-device gallery album bindings (best-effort).
      try {
        await api.put(`/devices/${editingDevice.id}/albums`, {
          source: 'gallery',
          album_ids: deviceGalleryAlbumIds.value,
        });
      } catch (e: any) {
        showMessage(
          'Frame saved, but failed to save gallery album bindings: ' +
            (e.response?.data?.error || e.message),
          true
        );
      }

      // Persist per-device Immich album bindings (best-effort).
      if (hasConnections('immich')) {
        try {
          await api.put(`/devices/${editingDevice.id}/albums`, {
            source: 'immich',
            album_ids: deviceImmichAlbumIds.value,
          });
        } catch (e: any) {
          showMessage(
            'Frame saved, but failed to save Immich album bindings: ' +
              (e.response?.data?.error || e.message),
            true
          );
        }
      }

      // Persist per-device Nextcloud album bindings (best-effort).
      if (hasConnections('nextcloud_memories')) {
        try {
          await api.put(`/devices/${editingDevice.id}/albums`, {
            source: 'nextcloud_memories',
            album_ids: deviceNextcloudAlbumIds.value,
          });
        } catch (e: any) {
          showMessage(
            'Frame saved, but failed to save Nextcloud album bindings: ' +
              (e.response?.data?.error || e.message),
            true
          );
        }
      }

      // Persist per-device Synology album bindings (best-effort).
      if (hasConnections('synology_photos')) {
        try {
          await api.put(`/devices/${editingDevice.id}/albums`, {
            source: 'synology_photos',
            album_ids: deviceSynologyAlbumIds.value,
          });
        } catch (e: any) {
          showMessage(
            'Frame saved, but failed to save Synology album bindings: ' +
              (e.response?.data?.error || e.message),
            true
          );
        }
      }

      // Persist per-device topic bindings (best-effort).
      const topicBindings: Record<string, number[]> = {
        unsplash: deviceUnsplashAlbumIds.value,
        pexels: devicePexelsAlbumIds.value,
      };
      for (const [source, album_ids] of Object.entries(topicBindings)) {
        if (!hasConnections(source)) continue;
        try {
          await api.put(`/devices/${editingDevice.id}/albums`, {
            source,
            album_ids,
          });
        } catch (e: any) {
          showMessage(
            `Frame saved, but failed to save ${source} album bindings: ` +
              (e.response?.data?.error || e.message),
            true
          );
        }
      }

      // The dialog stays open with the error, to save again
      if (!bindingsSaved) {
        await loadDevices();
        return;
      }
      if (result.push_result === 'synced') {
        showMessage('Frame saved and its settings sent.' + passwordNote);
      } else if (result.push_result === 'unchanged') {
        // Only server-side settings changed; the frame was not contacted.
        showMessage('Frame saved.' + passwordNote);
      } else if (result.push_result === 'auth_required') {
        // Saved server-side and delivered with the frame's next image fetch
        // (the frame's own channel, not password-gated); only the direct
        // push was refused. Asked for the password once the dialog is away.
        showMessage(
          "Frame saved. It refused the server's password, so it gets its settings with its next picture." +
            passwordNote
        );
        pushRefused = true;
      } else {
        showMessage(
          'Frame saved. It is offline and gets its settings with its next picture.' +
            passwordNote
        );
      }
    }
    await loadDevices();
    showEditDeviceDialog.value = false;
    if (pushRefused && savedId) {
      const refused = availableDevices.value.find(
        (d: Device) => d.id === savedId
      );
      if (refused?.auth_required && authStore.isLoggedIn) {
        void promptFramePassword(refused);
      }
    }
  } catch (e: any) {
    showMessage(
      'Failed to save the frame: ' + (e.response?.data?.error || e.message),
      true
    );
  } finally {
    savingDeviceConfig.value = false;
  }
};

// Closing the device dialog, however it opens next (another device, the
// same one, or Add Device), leaves any frame password request still in
// flight to the device list alone.
watch(showEditDeviceDialog, (open) => {
  if (!open) {
    framePasswordGeneration++;
    resetFramePasswordState();
    // What was changed in the dialog and not saved goes
    if (openDevice.value) void readFrame(openDevice.value);
  }
});

let devicesLoading = 0;
const loadDevices = async () => {
  devicesLoading++;
  try {
    availableDevices.value = await listDevices();
    devicesLoaded.value = true;
    devicesFailed.value = false;
    // A frame refusing the server gets asked about as soon as the list
    // shows it -- but not over the device dialog, where the field for it
    // is, not again once put off (see useFramePasswordPrompt), and not for
    // a session that ended while the list was loading.
    if (
      authStore.isLoggedIn &&
      !showEditDeviceDialog.value &&
      !confirmingRemoval
    ) {
      promptIfNeeded(availableDevices.value);
    }
  } catch (e) {
    console.error('Failed to list devices', e);
    devicesFailed.value = true;
  } finally {
    devicesLoading--;
  }
};

// The frames change their pictures and go to sleep by themselves: read them
// again when they come into view and while they are, but not under a dialog
// about one.
const FRAMES_REFRESH_MS = 10000;
const refreshFrames = () => {
  if (
    devicesLoaded.value &&
    activeMainTab.value === 'frames' &&
    !document.hidden &&
    !devicesLoading &&
    !showEditDeviceDialog.value &&
    !framePasswordPrompt.show &&
    !confirmingRemoval
  ) {
    loadDevices();
  }
};
watch(activeMainTab, refreshFrames);
// Each from its top: the tabs and the frames are chosen from further down too
watch([activeMainTab, openFrame], () => window.scrollTo(0, 0));
let framesTimer: number | undefined;
onMounted(() => {
  document.addEventListener('visibilitychange', refreshFrames);
  framesTimer = window.setInterval(refreshFrames, FRAMES_REFRESH_MS);
});
onUnmounted(() => {
  document.removeEventListener('visibilitychange', refreshFrames);
  window.clearInterval(framesTimer);
});

let confirmingRemoval = false;
const removeDevice = async (id: number) => {
  confirmingRemoval = true;
  const response = await confirmDialog.value.open(
    'Remove this frame from the server? The frame itself is not changed.',
    'Remove frame'
  );
  confirmingRemoval = false;

  if (!response) return;

  try {
    await deleteDevice(id);
    await loadDevices();
    showMessage('Frame removed');
  } catch (e) {
    showMessage('Failed to remove the frame', true);
  }
};

const { showMessage } = useSnackbar();

const form = reactive({
  Orientation: 'landscape',
  DisplayWidth: 800,
  DisplayHeight: 480,
  CollageMode: false,
  show_date: true,
  show_weather: true,
  weather_lat: '',
  weather_lon: '',
  google_client_id: '',
  google_client_secret: '',
  telegram_bot_token: '',
  telegram_push_enabled: false,
  telegram_target_device_id: [] as number[],
  telegram_album_id: '',
  openai_api_key: '',
  google_api_key: '',
  // Device-facing base URL for image requests (e.g. http://homeassistant.local:9608).
  // Empty = derive from the browser's location.
  device_image_base_url: '',
  device_host: '', // Keep for backward compatibility/display? Or remove. Remove from form, keep in store maybe?
});

// Synced (persisted) albums of a connection-backed source available for
// per-device binding. Items use the internal album row id (number) as the
// value. A frame bound to one connection sees that connection's albums (its
// selections on the others are kept, unseen, for when it switches back); one
// on 'Any' sees every connection's, each name prefixed with the connection's
// so two servers' "Family" albums can be told apart.
const connectionAlbumOptions = (
  source: string,
  albums: any[],
  selected: number[]
) => {
  const bound =
    selectedSource.value === source ? selectedConnectionId.value : null;
  const several = !bound && connectionsStore.hasSeveral(source);
  return albumOptionsForDevice(albums, selected, bound, several);
};
// Every source's selection is saved, shown or not: a frame switched to
// another source or connection and back finds its albums still ticked. The
// server only serves from the selection of the connection the frame is on.
const deviceGalleryAlbumOptions = computed(() =>
  connectionAlbumOptions(
    'gallery',
    deviceGallerySyncedAlbums.value,
    deviceGalleryAlbumIds.value
  )
);
const deviceImmichAlbumOptions = computed(() =>
  connectionAlbumOptions(
    'immich',
    deviceImmichSyncedAlbums.value,
    deviceImmichAlbumIds.value
  )
);

// --- Gallery albums (folders inside the local gallery) ---
const newAlbumName = ref('');
const creatingAlbum = ref(false);
const renamingAlbumId = ref<number | null>(null);
const renamingAlbumName = ref('');
const telegramAlbumOptions = computed(() => [
  { id: '', name: 'No album (unfiled)' },
  ...galleryStore.albums.map((a: any) => ({ id: String(a.id), name: a.name })),
]);
const createGalleryAlbum = async () => {
  const name = newAlbumName.value.trim();
  if (!name) return;
  creatingAlbum.value = true;
  try {
    await galleryStore.createAlbum(name);
    newAlbumName.value = '';
  } catch (e: any) {
    showMessage(
      'Failed to create album: ' + (e.response?.data?.error || e.message),
      true
    );
  } finally {
    creatingAlbum.value = false;
  }
};
const startRenameAlbum = (album: any) => {
  renamingAlbumId.value = album.id;
  renamingAlbumName.value = album.name;
};
const saveAlbumName = async (album: any) => {
  if (renamingAlbumId.value !== album.id) return;
  renamingAlbumId.value = null;
  const name = renamingAlbumName.value.trim();
  if (!name || name === album.name) return;
  try {
    await galleryStore.renameAlbum(album.id, name);
  } catch (e: any) {
    showMessage(
      'Failed to rename album: ' + (e.response?.data?.error || e.message),
      true
    );
  }
};
const deleteGalleryAlbum = async (album: any, withPhotos: boolean) => {
  const n = album.asset_count || 0;
  const what = withPhotos
    ? `Delete the album "${album.name}" and its ${n} photo${n === 1 ? '' : 's'}? The photos are removed from this server.`
    : `Delete the album "${album.name}"? Its ${n} photo${n === 1 ? '' : 's'} stay in the gallery, unfiled.`;
  if (!(await confirmDialog.value.open(what))) return;
  try {
    await galleryStore.deleteAlbum(album.id, withPhotos);
    if (String(album.id) === String(form.telegram_album_id)) {
      form.telegram_album_id = '';
      await saveSettingsInternal();
    }
    showMessage(withPhotos ? 'Album and photos deleted.' : 'Album deleted.');
  } catch (e: any) {
    const inUse = inUseMessage(e, `The album "${album.name}"`);
    if (inUse) {
      await informPrompt(inUse, 'Album in use');
      return;
    }
    showMessage(
      'Failed to delete album: ' + (e.response?.data?.error || e.message),
      true
    );
  }
};
const deviceNextcloudAlbumOptions = computed(() =>
  connectionAlbumOptions(
    'nextcloud_memories',
    deviceNextcloudSyncedAlbums.value,
    deviceNextcloudAlbumIds.value
  )
);
const deviceSynologyAlbumOptions = computed(() =>
  connectionAlbumOptions(
    'synology_photos',
    deviceSynologySyncedAlbums.value,
    deviceSynologyAlbumIds.value
  )
);

const deviceUnsplashAlbumOptions = computed(() =>
  connectionAlbumOptions(
    'unsplash',
    deviceUnsplashSyncedAlbums.value,
    deviceUnsplashAlbumIds.value
  )
);
const devicePexelsAlbumOptions = computed(() =>
  connectionAlbumOptions(
    'pexels',
    devicePexelsSyncedAlbums.value,
    devicePexelsAlbumIds.value
  )
);

// Album search + checked-first sorting now live in <AlbumPicker>.

// The connection card started a sync or cleared photos: refresh the photos
// shown below it.
const onConnectionSynced = () => {
  galleryStore.triggerRefresh();
};
// Leaving a connection with unsynced album or topic changes: its card offers
// to sync now. The card is taken before the switch re-renders, while it is
// still mounted; the prompt itself only needs the store.
watch(sourceKey, () => {
  activeCard.value?.promptIfDirty?.();
});
const openSource = (conn: Connection) => {
  activeMainTab.value = 'photos';
  sourceKey.value = `conn:${conn.id}`;
};
// The add dialog connected a new source: show it.
const onConnectionCreated = (conn: Connection) => {
  openSource(conn);
};
const openGoogleSettings = () => {
  showAddConnection.value = false;
  showAddCalendar.value = false;
  activeMainTab.value = 'settings';
  settingsTab.value = 'general';
};

// Delete all photos for a given image source. Also disables that source's
// album sync on the backend, so refresh the sync-selection UI afterwards.
const deletingAllPhotos = ref(false);
const deleteAllPhotosForSource = async (source: 'gallery') => {
  if (
    !(await confirmDialog.value.open(
      'Delete all photos for this source? This also turns off its album sync.'
    ))
  )
    return;

  deletingAllPhotos.value = true;
  try {
    await api.delete('/gallery/photos?source=' + source);

    showMessage('All photos deleted.');

    // Refresh the gallery view (photos + album chips).
    galleryStore.triggerRefresh();
  } catch (e: any) {
    showMessage(
      'Failed to delete photos: ' + (e.response?.data?.error || e.message),
      true
    );
  } finally {
    deletingAllPhotos.value = false;
  }
};

onMounted(async () => {
  await store.fetchSettings();
  Object.assign(form, {
    Orientation: store.settings.orientation || 'landscape',
    DisplayWidth: parseInt(store.settings.display_width || '800'),
    DisplayHeight: parseInt(store.settings.display_height || '480'),
    CollageMode: store.settings.collage_mode === 'true',
    show_date: store.settings.show_date !== 'false',
    show_weather: store.settings.show_weather !== 'false',
    google_client_id: store.settings.google_client_id || '',
    // Secrets are write-only: blank fields, "(unchanged)" when one is stored.
    google_client_secret: '',
    telegram_bot_token: '',
    telegram_album_id: store.settings.telegram_album_id || '',
    telegram_push_enabled: store.settings.telegram_push_enabled === 'true',
    telegram_target_device_id: store.settings.telegram_target_device_id
      ? store.settings.telegram_target_device_id
          .split(',')
          .filter((id: string) => id)
          .map((id: string) => parseInt(id))
      : [],
    weather_lat: store.settings.weather_lat || '',
    weather_lon: store.settings.weather_lon || '',
    device_image_base_url: store.settings.device_image_base_url || '',
    openai_api_key: '',
    google_api_key: '',
  });

  // Run independent fetches in parallel
  const parallelFetches: Promise<void>[] = [
    loadDevices(),
    galleryStore.fetchAlbums(),
  ];

  // Connections (the cards load their own albums, topics and counts).
  parallelFetches.push(
    (async () => {
      try {
        await connectionsStore.fetch();
      } catch (e) {
        // Non-fatal: the gallery retries when opened.
      }
    })()
  );

  await Promise.all(parallelFetches);

  // Parse URL params for deep linking (e.g. from OAuth callback)
  const params = new URLSearchParams(window.location.search);
  const tab = params.get('tab');
  const source = params.get('source');
  const connection = Number(params.get('connection'));
  if (tab === 'calendar') {
    activeMainTab.value = 'settings';
    settingsTab.value = 'calendar';
  }

  if (connection > 0) {
    focusConnectionId.value = connection;
    // Fresh from the OAuth callback: the connection list must not show the
    // state it cached before the redirect.
    await connectionsStore.fetch();
    const connected = connectionsStore.byId(connection);
    if (connected && connected.source !== CALENDAR_SOURCE) {
      openSource(connected);
    }
  } else {
    // A provider named by the callback (an aborted sign-in) or by an old
    // #gtab= link: show its first connection.
    const provider =
      source === 'google' ? 'google_photos' : source || pendingProvider;
    const first = provider ? connectionsStore.bySource(provider)[0] : null;
    if (first) openSource(first);
  }

  // Clean up URL if params were present
  if (tab || source || connection) {
    window.history.replaceState(
      {},
      '',
      window.location.pathname + window.location.hash
    );
  }
});

// Chats the Telegram bot accepts photos from. Saved on its own, only when
// edited: the bot writes this setting itself when the first chat claims it,
// and saving a stale copy with the other settings would undo that claim.
const telegramAllowedChats = ref('');
watch(
  () => store.settings.telegram_allowed_chat_ids,
  (v) => {
    telegramAllowedChats.value = v || '';
  },
  { immediate: true }
);
const saveTelegramAllowedChats = async () => {
  await store.saveSettings({
    telegram_allowed_chat_ids: telegramAllowedChats.value.trim(),
  });
};

const hasSecret = (key: string) => !!store.settings[`has_${key}`];
const secretPlaceholder = (key: string) =>
  hasSecret(key) ? '(unchanged)' : undefined;

// A stored secret is never shown, so a blank field keeps it; this removes it.
const removeSecret = async (key: string) => {
  if (!(await confirmDialog.value.open('Remove the stored key?'))) return;
  try {
    await saveSettingsInternal([key]);
    showMessage('Key removed');
  } catch (err: any) {
    showMessage(err.message || 'Failed to remove the key', true);
  }
};

const saveSettingsInternal = async (clear: string[] = []) => {
  await store.saveSettings(
    {
      orientation: form.Orientation,
      display_width: String(form.DisplayWidth),
      display_height: String(form.DisplayHeight),
      collage_mode: String(form.CollageMode),
      show_date: String(form.show_date),
      show_weather: String(form.show_weather),
      google_client_id: form.google_client_id,
      google_client_secret: form.google_client_secret,
      telegram_bot_token: form.telegram_bot_token,
      telegram_album_id: String(form.telegram_album_id ?? ''),
      telegram_push_enabled: String(form.telegram_push_enabled),
      telegram_target_device_id: Array.isArray(form.telegram_target_device_id)
        ? form.telegram_target_device_id.join(',')
        : form.telegram_target_device_id,
      weather_lat: form.weather_lat,
      weather_lon: form.weather_lon,
      openai_api_key: form.openai_api_key,
      google_api_key: form.google_api_key,
      device_image_base_url: form.device_image_base_url,
    },
    clear
  );
  // Saved: show "(unchanged)" rather than keep the typed secret around.
  form.google_client_secret = '';
  form.telegram_bot_token = '';
  form.openai_api_key = '';
  form.google_api_key = '';
};

const save = async () => {
  try {
    await saveSettingsInternal();
    showMessage('Settings saved successfully');
  } catch (err: any) {
    showMessage(err.message || 'Failed to save settings', true);
  }
};

const disconnectTelegram = async () => {
  if (
    !(await confirmDialog.value.open(
      'Disconnect the Telegram bot? You can reconnect by entering a token again.'
    ))
  )
    return;
  form.telegram_push_enabled = false;
  await saveSettingsInternal(['telegram_bot_token']);
  showMessage('Telegram bot disconnected.');
};

// Get image endpoint URL
// Always use direct add-on port for device access (ESP32 devices access directly, not via ingress)
// Base URL derived from the browser's location — what /image resolves to
// when no explicit "Server URL for devices" is set. Shown as the field
// placeholder so the user sees the effective value.
const derivedServerBase = computed(() => {
  const protocol = window.location.protocol;
  const hostname = window.location.hostname;
  // Use configurable port via env var, default to 9607 for production
  const addonPort = import.meta.env.VITE_ADDON_PORT || '9607';
  return `${protocol}//${hostname}:${addonPort}`;
});

// Prefers the admin-configured device-facing base URL. The browser's
// window.location is unreliable for the URL pushed to frames (Tailscale,
// ingress, reverse proxies all change the hostname the browser used).
const getImageUrl = (source?: string) =>
  imageUrlFor(form.device_image_base_url, derivedServerBase.value, source);
</script>

<style scoped>
.bottom-tabs .main-tabs {
  width: 100%;
}
/* All five beside each other down to 320px */
.bottom-tabs :deep(.v-tab) {
  min-width: 0;
  padding: 0 2px;
  font-size: 0.75rem;
  letter-spacing: 0.02em;
  text-transform: none;
}
.bottom-tabs :deep(.v-tab .v-btn__prepend) {
  margin-bottom: 4px;
  padding: 4px 16px;
  border-radius: 16px;
}
.bottom-tabs :deep(.v-tab--selected .v-btn__prepend) {
  background: rgba(var(--v-theme-primary), 0.2);
}
/* Button groups wrap onto more rows on a narrow screen, each row full height */
.wrap-toggle {
  flex-wrap: wrap;
  height: auto !important;
}
.wrap-toggle :deep(.v-btn) {
  height: 48px !important;
}
/* The preview stays in sight while the controls scroll */
.sticky-preview {
  position: sticky;
  /* Up to the edge, over the padding of what scrolls */
  top: -16px;
  z-index: 1;
  padding-block: 16px 8px;
  background: rgb(var(--v-theme-surface));
}
.picture-preview {
  --tall: min(520px, 100vh - 300px);
  max-width: 480px;
}
/* One label width, so the processing sliders' tracks line up */
.proc-slider :deep(.v-input__prepend) {
  min-width: 84px;
}
.color-swatch {
  height: 60px;
  border-bottom: 1px solid rgba(0, 0, 0, 0.12);
}
</style>

<style>
/* Its overflow: hidden would keep the preview from sticking */
.v-window:has(.sticky-preview) {
  overflow: clip;
}
</style>
