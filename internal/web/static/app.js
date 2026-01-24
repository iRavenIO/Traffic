(function() {
    'use strict';

    // Map setup
    const map = L.map('map', {
        center: [30, 0],
        zoom: 2,
        minZoom: 2,
        maxZoom: 12,
        zoomControl: true,
        attributionControl: true
    });

    L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
        attribution: '&copy; OpenStreetMap contributors'
    }).addTo(map);

    // State
    const markers = new Map(); // key -> { marker, timeout, event }
    const apps = new Map(); // bundleID/name -> { count, blocked, countries }
    const TTL = 5 * 60 * 1000; // 5 minutes in ms
    let ws = null;
    let reconnectTimer = null;
    const maxLogEntries = 30;
    let selectedApp = null; // null = show all

    // Filter state
    let filterTCP = true;
    let filterUDP = true;
    let filterCountry = '';
    let filterPort = 0;

    // DOM elements
    const totalEventsEl = document.getElementById('total-events');
    const tcpCountEl = document.getElementById('tcp-count');
    const udpCountEl = document.getElementById('udp-count');
    const blockedCountEl = document.getElementById('blocked-count');
    const eventsPerMinEl = document.getElementById('events-per-min');
    const topCountriesEl = document.getElementById('top-countries');
    const logEntriesEl = document.getElementById('log-entries');
    const connectionStatusEl = document.getElementById('connection-status');
    const appsListEl = document.getElementById('apps-list');
    const appSearchEl = document.getElementById('app-search');
    const appsClearBtn = document.getElementById('apps-clear-filter');
    const enforcementToggle = document.getElementById('enforcement-toggle');
    const rulesBtn = document.getElementById('rules-btn');
    const rulesModal = document.getElementById('rules-modal');
    const rulesModalClose = document.getElementById('rules-modal-close');
    const rulesListEl = document.getElementById('rules-list');
    const ruleAppSelect = document.getElementById('rule-app');
    const ruleAddBtn = document.getElementById('rule-add-btn');
    const appFilterBadge = document.getElementById('app-filter-badge');
    const appFilterLabel = document.getElementById('app-filter-label');
    const appFilterClear = document.getElementById('app-filter-clear');
    const noPointsMsg = document.getElementById('no-points-msg');

    // Stable app identity: prefer bundleID, else process name
    function getAppKey(event) {
        return event.bundle_id || event.process_name || '';
    }

    // Get display name for an app key
    function getAppDisplayName(appKey) {
        if (apps.has(appKey)) {
            return apps.get(appKey).name;
        }
        // If it looks like a bundle ID, use last component
        if (appKey.indexOf('.') !== -1) {
            var parts = appKey.split('.');
            return parts[parts.length - 1];
        }
        return appKey || 'Unknown';
    }

    // Set the active app filter (used by both marker click and panel click)
    function setAppFilter(appKey) {
        selectedApp = appKey;
        appsClearBtn.style.display = 'block';
        appFilterBadge.style.display = 'flex';
        appFilterLabel.textContent = 'Filter: ' + getAppDisplayName(appKey);
        refreshMarkers();
        renderAppsList();
        updateNoPointsMessage();
    }

    // Clear the active app filter
    function clearAppFilter() {
        selectedApp = null;
        appsClearBtn.style.display = 'none';
        appFilterBadge.style.display = 'none';
        noPointsMsg.style.display = 'none';
        refreshMarkers();
        renderAppsList();
    }

    // Check and show/hide "no points" message
    function updateNoPointsMessage() {
        if (!selectedApp) {
            noPointsMsg.style.display = 'none';
            return;
        }
        var hasVisible = false;
        markers.forEach(function(entry) {
            if (entry.appKeys.has(selectedApp)) {
                hasVisible = true;
            }
        });
        if (!hasVisible) {
            noPointsMsg.textContent = 'No points for ' + getAppDisplayName(selectedApp) + ' in last 5 minutes';
            noPointsMsg.style.display = 'block';
        } else {
            noPointsMsg.style.display = 'none';
        }
    }

    // Filter elements
    document.getElementById('filter-tcp').addEventListener('change', function() {
        filterTCP = this.checked;
        refreshMarkers();
    });
    document.getElementById('filter-udp').addEventListener('change', function() {
        filterUDP = this.checked;
        refreshMarkers();
    });
    document.getElementById('filter-country').addEventListener('input', function() {
        filterCountry = this.value.toUpperCase().trim();
        refreshMarkers();
    });
    document.getElementById('filter-port').addEventListener('input', function() {
        filterPort = parseInt(this.value) || 0;
        refreshMarkers();
    });

    // Apps panel
    appSearchEl.addEventListener('input', function() {
        renderAppsList();
    });
    appsClearBtn.addEventListener('click', function() {
        clearAppFilter();
    });

    // Filter badge clear button
    appFilterClear.addEventListener('click', function(e) {
        e.stopPropagation();
        clearAppFilter();
    });

    // Map click on empty area clears app filter
    map.on('click', function() {
        if (selectedApp) {
            clearAppFilter();
        }
    });

    // Enforcement toggle
    enforcementToggle.addEventListener('change', function() {
        const endpoint = this.checked ? '/api/enforcement/enable' : '/api/enforcement/disable';
        fetch(endpoint, { method: 'POST' });
    });

    // Rules modal
    rulesBtn.addEventListener('click', function() {
        rulesModal.style.display = 'flex';
        loadRules();
        populateAppSelect();
    });
    rulesModalClose.addEventListener('click', function() {
        rulesModal.style.display = 'none';
    });
    rulesModal.addEventListener('click', function(e) {
        if (e.target === rulesModal) rulesModal.style.display = 'none';
    });

    // Add rule
    ruleAddBtn.addEventListener('click', function() {
        const countriesRaw = document.getElementById('rule-countries').value.trim();
        const countries = countriesRaw.split(',').map(function(c) { return c.trim().toUpperCase(); }).filter(Boolean);
        const rule = {
            app_identifier: ruleAppSelect.value,
            app_name: ruleAppSelect.options[ruleAppSelect.selectedIndex].text,
            mode: document.getElementById('rule-mode').value,
            countries: countries,
            priority: parseInt(document.getElementById('rule-priority').value) || 100,
            enabled: true
        };
        fetch('/api/rules', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(rule)
        }).then(function() { loadRules(); });
    });

    function shouldShow(event) {
        if (event.protocol === 'TCP' && !filterTCP) return false;
        if (event.protocol === 'UDP' && !filterUDP) return false;
        if (filterCountry && event.country !== filterCountry) return false;
        if (filterPort && event.dst_port !== filterPort) return false;
        if (selectedApp && getAppKey(event) !== selectedApp) return false;
        return true;
    }

    function shouldShowMarker(entry) {
        // Protocol/country/port filters use the last event
        var event = entry.event;
        if (event.protocol === 'TCP' && !filterTCP) return false;
        if (event.protocol === 'UDP' && !filterUDP) return false;
        if (filterCountry && event.country !== filterCountry) return false;
        if (filterPort && event.dst_port !== filterPort) return false;
        // App filter checks the full set of apps at this location
        if (selectedApp && !entry.appKeys.has(selectedApp)) return false;
        return true;
    }

    function getMarkerSize(count) {
        if (count <= 1) return 8;
        if (count <= 5) return 12;
        if (count <= 20) return 16;
        if (count <= 50) return 22;
        return 28;
    }

    function getMarkerColor(event) {
        if (event.action === 'DROP') return '#e57373';
        if (event.protocol === 'TCP') return '#4fc3f7';
        return '#81c784';
    }

    function getMarkerClass(event) {
        if (event.action === 'DROP') return 'pulse-marker blocked-marker';
        return 'pulse-marker';
    }

    function createMarkerIcon(event, count) {
        const size = getMarkerSize(count || 1);
        const color = getMarkerColor(event);
        const cls = getMarkerClass(event);
        return L.divIcon({
            className: cls,
            html: '<div style="' +
                'width: ' + size + 'px;' +
                'height: ' + size + 'px;' +
                'background: ' + color + ';' +
                'border-radius: 50%;' +
                'opacity: 0.85;' +
                'border: 2px solid rgba(255,255,255,0.3);' +
            '"></div>',
            iconSize: [size, size],
            iconAnchor: [size/2, size/2]
        });
    }

    function addOrUpdateMarker(event) {
        // Track app regardless of filter (so apps panel stays populated)
        trackApp(event);

        const key = event.lat.toFixed(2) + ',' + event.lon.toFixed(2);
        const existing = markers.get(key);
        const appKey = getAppKey(event);

        if (existing) {
            existing.count = (existing.count || 1) + 1;
            existing.event = event;
            if (appKey && !existing.appKeys.has(appKey)) {
                existing.appKeys.add(appKey);
            }
            existing.marker.setIcon(createMarkerIcon(event, existing.count));

            const popupContent = buildPopup(event, existing.count, existing.ports);
            existing.marker.setPopupContent(popupContent);

            if (!existing.ports.includes(event.dst_port)) {
                existing.ports.push(event.dst_port);
                if (existing.ports.length > 10) existing.ports.shift();
            }

            clearTimeout(existing.timeout);
            existing.timeout = setTimeout(function() { removeMarker(key); }, TTL);
            existing.expiresAt = Date.now() + TTL;

            // Update visibility based on current filter
            const visible = shouldShowMarker(existing);
            if (visible && !map.hasLayer(existing.marker)) {
                existing.marker.addTo(map);
            } else if (!visible && map.hasLayer(existing.marker)) {
                map.removeLayer(existing.marker);
            }

            // Update no-points message if filter is active
            if (selectedApp) updateNoPointsMessage();
        } else {
            const appKeys = new Set();
            if (appKey) appKeys.add(appKey);

            const entry = {
                marker: null,
                timeout: null,
                event: event,
                count: 1,
                ports: [event.dst_port],
                expiresAt: Date.now() + TTL,
                appKeys: appKeys
            };

            const marker = L.marker([event.lat, event.lon], {
                icon: createMarkerIcon(event, 1)
            });

            const popupContent = buildPopup(event, 1, [event.dst_port]);
            marker.bindPopup(popupContent);

            // Marker click: set app filter and stop propagation
            marker.on('click', function(e) {
                L.DomEvent.stopPropagation(e);
                var clickedEntry = markers.get(key);
                if (clickedEntry) {
                    // Use the latest event's appKey from this marker
                    var clickedAppKey = getAppKey(clickedEntry.event);
                    if (clickedAppKey) {
                        setAppFilter(clickedAppKey);
                    }
                }
            });

            entry.marker = marker;
            entry.timeout = setTimeout(function() { removeMarker(key); }, TTL);

            // Only add to map if it passes the filter
            if (shouldShowMarker(entry)) {
                marker.addTo(map);
            }

            markers.set(key, entry);

            // Update no-points message if filter is active
            if (selectedApp) updateNoPointsMessage();
        }
    }

    function buildPopup(event, count, ports) {
        const location = event.city
            ? event.city + ', ' + event.country_name
            : event.country_name;
        const portsStr = ports && ports.length > 0
            ? ports.slice(0, 5).join(', ')
            : event.dst_port;
        const statusStr = event.action === 'DROP'
            ? '<span style="color:#e57373;font-weight:600;">Blocked</span>'
            : '<span style="color:#81c784;">Allowed</span>';
        const appName = event.process_name || 'Unknown';
        const bundleStr = event.bundle_id
            ? '<br><span style="color:#888;font-size:10px;">' + event.bundle_id + '</span>'
            : '';
        const timeStr = event.timestamp
            ? new Date(event.timestamp).toLocaleTimeString()
            : '';
        return '<strong style="color:#4fc3f7;">' + appName + '</strong>' + bundleStr + '<br>' +
            '<span style="color:#ffb74d;">' + location + '</span><br>' +
            event.protocol + ' &rarr; ' + (event.dst_ip ? event.dst_ip + ':' : '') + portsStr + '<br>' +
            'Connections: ' + count + '<br>' +
            'Status: ' + statusStr +
            (timeStr ? '<br>Time: ' + timeStr : '') +
            (event.org ? '<br>Org: ' + event.org : '') +
            '<br><span style="color:#666;font-size:10px;margin-top:4px;display:inline-block;">Click empty map to show all apps</span>';
    }

    function removeMarker(key) {
        const entry = markers.get(key);
        if (entry) {
            map.removeLayer(entry.marker);
            clearTimeout(entry.timeout);
            markers.delete(key);
            // Update no-points message if filter is active
            if (selectedApp) updateNoPointsMessage();
        }
    }

    function refreshMarkers() {
        markers.forEach(function(entry, key) {
            const visible = shouldShowMarker(entry);
            if (visible && !map.hasLayer(entry.marker)) {
                entry.marker.addTo(map);
            } else if (!visible && map.hasLayer(entry.marker)) {
                map.removeLayer(entry.marker);
            }
        });
    }

    function trackApp(event) {
        const appKey = getAppKey(event);
        if (!appKey) return;

        if (apps.has(appKey)) {
            const app = apps.get(appKey);
            app.count++;
            if (event.action === 'DROP') app.blocked++;
            if (!app.countries.includes(event.country) && app.countries.length < 5) {
                app.countries.push(event.country);
            }
            app.lastSeen = Date.now();
        } else {
            apps.set(appKey, {
                name: event.process_name || appKey,
                bundleID: event.bundle_id || '',
                count: 1,
                blocked: event.action === 'DROP' ? 1 : 0,
                countries: [event.country],
                lastSeen: Date.now()
            });
        }
        renderAppsList();
    }

    function renderAppsList() {
        const search = appSearchEl.value.toLowerCase();
        const sorted = Array.from(apps.entries()).sort(function(a, b) {
            return b[1].count - a[1].count;
        });

        appsListEl.innerHTML = '';
        sorted.forEach(function(entry) {
            var key = entry[0];
            var app = entry[1];
            if (search && !app.name.toLowerCase().includes(search) && !key.toLowerCase().includes(search)) return;

            var item = document.createElement('div');
            item.className = 'app-item' + (selectedApp === key ? ' selected' : '');
            var initial = app.name.charAt(0).toUpperCase();
            var blockedBadge = app.blocked > 0
                ? '<span class="app-blocked">' + app.blocked + '</span>'
                : '';
            item.innerHTML = '<span class="app-icon">' + initial + '</span>' +
                '<span class="app-name">' + app.name + '</span>' +
                '<span class="app-count">' + app.count + '</span>' +
                blockedBadge;
            item.addEventListener('click', function() {
                setAppFilter(key);
            });
            appsListEl.appendChild(item);
        });
    }

    function addLogEntry(event) {
        if (!shouldShow(event)) return;

        const time = new Date(event.timestamp).toLocaleTimeString();
        const protoClass = event.protocol === 'TCP' ? 'proto-tcp' : 'proto-udp';
        const location = event.city
            ? event.country + ' (' + event.city + ')'
            : event.country_name || event.country;
        const appPrefix = event.process_name ? '[' + event.process_name + '] ' : '';
        const actionSuffix = event.action === 'DROP' ? ' <span class="log-blocked">(BLOCKED)</span>' : '';
        const entryClass = event.action === 'DROP' ? 'log-entry log-entry-blocked' : 'log-entry';

        const entry = document.createElement('div');
        entry.className = entryClass;
        entry.innerHTML = time + ' ' + appPrefix + '<span class="' + protoClass + '">' + event.protocol + '</span> &rarr; ' + event.dst_ip + ':' + event.dst_port + ' <span class="location">' + location + '</span>' + actionSuffix;

        logEntriesEl.insertBefore(entry, logEntriesEl.firstChild);

        while (logEntriesEl.children.length > maxLogEntries) {
            logEntriesEl.removeChild(logEntriesEl.lastChild);
        }
    }

    function updateStats(stats) {
        totalEventsEl.textContent = stats.total_events || 0;
        tcpCountEl.textContent = stats.tcp_count || 0;
        udpCountEl.textContent = stats.udp_count || 0;
        blockedCountEl.textContent = stats.blocked_count || 0;
        eventsPerMinEl.textContent = (stats.events_per_min || 0).toFixed(1);
        enforcementToggle.checked = stats.enforcement_on || false;

        // Update apps from stats
        if (stats.top_apps) {
            stats.top_apps.forEach(function(as) {
                var appKey = as.bundle_id || as.app_name;
                if (!appKey) return;
                apps.set(appKey, {
                    name: as.app_name || appKey,
                    bundleID: as.bundle_id || '',
                    count: as.count,
                    blocked: as.blocked || 0,
                    countries: as.top_countries || [],
                    lastSeen: Date.now()
                });
            });
            renderAppsList();
        }

        // Top countries
        topCountriesEl.innerHTML = '';
        if (stats.top_countries) {
            stats.top_countries.forEach(function(c) {
                const row = document.createElement('div');
                row.className = 'country-row';
                row.innerHTML = '<span>' + (c.country_name || c.country) + '</span><span class="count">' + c.count + '</span>';
                topCountriesEl.appendChild(row);
            });
        }
    }

    function handleInitMarkers(markersList) {
        if (!markersList) return;
        markersList.forEach(function(m) {
            const event = {
                lat: m.lat,
                lon: m.lon,
                country: m.country,
                country_name: m.country_name,
                city: m.city || '',
                dst_ip: '',
                dst_port: m.ports && m.ports.length > 0 ? m.ports[0] : 0,
                protocol: m.tcp_count >= m.udp_count ? 'TCP' : 'UDP',
                org: '',
                asn: '',
                timestamp: m.last_seen,
                process_name: m.app_name || '',
                bundle_id: '',
                action: m.blocked_count > 0 ? 'DROP' : (m.action || 'ALLOW')
            };

            // Build set of app keys from the server-provided list
            const appKeys = new Set();
            if (m.app_names && m.app_names.length > 0) {
                m.app_names.forEach(function(name) { appKeys.add(name); });
            } else if (m.app_name) {
                appKeys.add(m.app_name);
            }

            const key = m.lat.toFixed(2) + ',' + m.lon.toFixed(2);
            const marker = L.marker([m.lat, m.lon], {
                icon: createMarkerIcon(event, m.count)
            });

            const popupContent = buildPopup(event, m.count, m.ports || []);
            marker.bindPopup(popupContent);

            // Marker click: filter by app
            marker.on('click', function(e) {
                L.DomEvent.stopPropagation(e);
                var clickedEntry = markers.get(key);
                if (clickedEntry) {
                    var clickedAppKey = getAppKey(clickedEntry.event);
                    if (clickedAppKey) {
                        setAppFilter(clickedAppKey);
                    }
                }
            });

            const expiresAt = new Date(m.expires_at).getTime();
            const remaining = Math.max(expiresAt - Date.now(), 1000);
            const timeout = setTimeout(function() { removeMarker(key); }, remaining);

            const entry = {
                marker: marker,
                timeout: timeout,
                event: event,
                count: m.count,
                ports: m.ports || [],
                expiresAt: expiresAt,
                appKeys: appKeys
            };

            // Only add to map if it passes the filter
            if (shouldShowMarker(entry)) {
                marker.addTo(map);
            }

            markers.set(key, entry);
        });
    }

    // Rules management
    function loadRules() {
        fetch('/api/rules').then(function(r) { return r.json(); }).then(function(rulesList) {
            rulesListEl.innerHTML = '';
            if (!rulesList || rulesList.length === 0) {
                rulesListEl.innerHTML = '<div class="no-rules">No rules configured</div>';
                return;
            }
            rulesList.forEach(function(rule) {
                var item = document.createElement('div');
                item.className = 'rule-item';
                var modeLabel = rule.mode === 'ALLOW_ONLY' ? 'Allow Only' : 'Deny List';
                item.innerHTML = '<div class="rule-info">' +
                    '<strong>' + (rule.app_name || rule.app_identifier) + '</strong>' +
                    '<span class="rule-mode">' + modeLabel + '</span>' +
                    '<span class="rule-countries">' + (rule.countries || []).join(', ') + '</span>' +
                    '<span class="rule-priority">P' + rule.priority + '</span>' +
                    '</div>' +
                    '<button class="rule-delete" data-id="' + rule.id + '">&times;</button>';
                rulesListEl.appendChild(item);
            });
            // Delete handlers
            rulesListEl.querySelectorAll('.rule-delete').forEach(function(btn) {
                btn.addEventListener('click', function() {
                    fetch('/api/rules/' + this.dataset.id, { method: 'DELETE' })
                        .then(function() { loadRules(); });
                });
            });
        }).catch(function() {
            rulesListEl.innerHTML = '<div class="no-rules">Failed to load rules</div>';
        });
    }

    function populateAppSelect() {
        // Reset to just wildcard
        while (ruleAppSelect.options.length > 1) ruleAppSelect.remove(1);
        apps.forEach(function(app, key) {
            var opt = document.createElement('option');
            opt.value = app.bundleID || key;
            opt.textContent = app.name;
            ruleAppSelect.appendChild(opt);
        });
    }

    // WebSocket connection
    function connect() {
        const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        const wsUrl = protocol + '//' + window.location.host + '/ws';

        ws = new WebSocket(wsUrl);

        ws.onopen = function() {
            connectionStatusEl.textContent = 'Connected';
            connectionStatusEl.className = 'connected';
            if (reconnectTimer) {
                clearTimeout(reconnectTimer);
                reconnectTimer = null;
            }
        };

        ws.onclose = function() {
            connectionStatusEl.textContent = 'Disconnected';
            connectionStatusEl.className = 'disconnected';
            scheduleReconnect();
        };

        ws.onerror = function() {
            connectionStatusEl.textContent = 'Error';
            connectionStatusEl.className = 'disconnected';
        };

        ws.onmessage = function(evt) {
            try {
                const msg = JSON.parse(evt.data);
                switch (msg.type) {
                    case 'event':
                        addOrUpdateMarker(msg.payload);
                        addLogEntry(msg.payload);
                        break;
                    case 'stats':
                        updateStats(msg.payload);
                        break;
                    case 'init':
                        handleInitMarkers(msg.payload);
                        break;
                }
            } catch (e) {
                console.error('WebSocket message parse error:', e);
            }
        };
    }

    function scheduleReconnect() {
        if (!reconnectTimer) {
            reconnectTimer = setTimeout(function() {
                reconnectTimer = null;
                connect();
            }, 3000);
        }
    }

    // Start
    connect();

    // Load initial enforcement state
    fetch('/api/enforcement').then(function(r) { return r.json(); }).then(function(data) {
        enforcementToggle.checked = data.enabled || false;
    }).catch(function() {});

    // Periodic cleanup of expired markers
    setInterval(function() {
        const now = Date.now();
        markers.forEach(function(entry, key) {
            if (entry.expiresAt && entry.expiresAt < now) {
                removeMarker(key);
            }
        });
    }, 10000);

})();
