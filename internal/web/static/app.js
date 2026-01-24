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
    const TTL = 5 * 60 * 1000; // 5 minutes in ms
    let ws = null;
    let reconnectTimer = null;
    const maxLogEntries = 30;

    // Filter state
    let filterTCP = true;
    let filterUDP = true;
    let filterCountry = '';
    let filterPort = 0;

    // DOM elements
    const totalEventsEl = document.getElementById('total-events');
    const tcpCountEl = document.getElementById('tcp-count');
    const udpCountEl = document.getElementById('udp-count');
    const eventsPerMinEl = document.getElementById('events-per-min');
    const topCountriesEl = document.getElementById('top-countries');
    const logEntriesEl = document.getElementById('log-entries');
    const connectionStatusEl = document.getElementById('connection-status');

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

    function shouldShow(event) {
        if (event.protocol === 'TCP' && !filterTCP) return false;
        if (event.protocol === 'UDP' && !filterUDP) return false;
        if (filterCountry && event.country !== filterCountry) return false;
        if (filterPort && event.dst_port !== filterPort) return false;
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
        if (event.protocol === 'TCP') return '#4fc3f7';
        return '#81c784';
    }

    function createMarkerIcon(event, count) {
        const size = getMarkerSize(count || 1);
        const color = getMarkerColor(event);
        return L.divIcon({
            className: 'pulse-marker',
            html: `<div style="
                width: ${size}px;
                height: ${size}px;
                background: ${color};
                border-radius: 50%;
                opacity: 0.85;
                border: 2px solid rgba(255,255,255,0.3);
            "></div>`,
            iconSize: [size, size],
            iconAnchor: [size/2, size/2]
        });
    }

    function addOrUpdateMarker(event) {
        if (!shouldShow(event)) return;

        const key = `${event.lat.toFixed(2)},${event.lon.toFixed(2)}`;
        const existing = markers.get(key);

        if (existing) {
            // Update existing marker
            existing.count = (existing.count || 1) + 1;
            existing.event = event;
            existing.marker.setIcon(createMarkerIcon(event, existing.count));

            const popupContent = buildPopup(event, existing.count, existing.ports);
            existing.marker.setPopupContent(popupContent);

            // Track ports
            if (!existing.ports.includes(event.dst_port)) {
                existing.ports.push(event.dst_port);
                if (existing.ports.length > 10) existing.ports.shift();
            }

            // Reset TTL timer
            clearTimeout(existing.timeout);
            existing.timeout = setTimeout(() => removeMarker(key), TTL);
            existing.expiresAt = Date.now() + TTL;
        } else {
            // Create new marker
            const marker = L.marker([event.lat, event.lon], {
                icon: createMarkerIcon(event, 1)
            }).addTo(map);

            const popupContent = buildPopup(event, 1, [event.dst_port]);
            marker.bindPopup(popupContent);

            const timeout = setTimeout(() => removeMarker(key), TTL);

            markers.set(key, {
                marker: marker,
                timeout: timeout,
                event: event,
                count: 1,
                ports: [event.dst_port],
                expiresAt: Date.now() + TTL
            });
        }
    }

    function buildPopup(event, count, ports) {
        const location = event.city
            ? `${event.city}, ${event.country_name}`
            : event.country_name;
        const portsStr = ports && ports.length > 0
            ? ports.slice(0, 5).join(', ')
            : event.dst_port;
        return `
            <strong>${location}</strong><br>
            IP: ${event.dst_ip}<br>
            Connections: ${count}<br>
            Protocol: ${event.protocol}<br>
            Ports: ${portsStr}<br>
            ${event.org ? 'Org: ' + event.org + '<br>' : ''}
            ${event.asn ? 'ASN: ' + event.asn : ''}
        `;
    }

    function removeMarker(key) {
        const entry = markers.get(key);
        if (entry) {
            map.removeLayer(entry.marker);
            clearTimeout(entry.timeout);
            markers.delete(key);
        }
    }

    function refreshMarkers() {
        // Re-evaluate visibility of all markers
        markers.forEach((entry, key) => {
            const visible = shouldShow(entry.event);
            if (visible && !map.hasLayer(entry.marker)) {
                entry.marker.addTo(map);
            } else if (!visible && map.hasLayer(entry.marker)) {
                map.removeLayer(entry.marker);
            }
        });
    }

    function addLogEntry(event) {
        if (!shouldShow(event)) return;

        const time = new Date(event.timestamp).toLocaleTimeString();
        const protoClass = event.protocol === 'TCP' ? 'proto-tcp' : 'proto-udp';
        const location = event.city
            ? `${event.country} (${event.city})`
            : event.country_name || event.country;

        const entry = document.createElement('div');
        entry.className = 'log-entry';
        entry.innerHTML = `${time} <span class="${protoClass}">${event.protocol}</span> → ${event.dst_ip}:${event.dst_port} <span class="location">${location}</span>`;

        logEntriesEl.insertBefore(entry, logEntriesEl.firstChild);

        // Limit log entries
        while (logEntriesEl.children.length > maxLogEntries) {
            logEntriesEl.removeChild(logEntriesEl.lastChild);
        }
    }

    function updateStats(stats) {
        totalEventsEl.textContent = stats.total_events || 0;
        tcpCountEl.textContent = stats.tcp_count || 0;
        udpCountEl.textContent = stats.udp_count || 0;
        eventsPerMinEl.textContent = (stats.events_per_min || 0).toFixed(1);

        // Top countries
        topCountriesEl.innerHTML = '';
        if (stats.top_countries) {
            stats.top_countries.forEach(function(c) {
                const row = document.createElement('div');
                row.className = 'country-row';
                row.innerHTML = `<span>${c.country_name || c.country}</span><span class="count">${c.count}</span>`;
                topCountriesEl.appendChild(row);
            });
        }
    }

    function handleInitMarkers(markersList) {
        if (!markersList) return;
        markersList.forEach(function(m) {
            // Create synthetic event from aggregated marker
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
                timestamp: m.last_seen
            };

            const key = `${m.lat.toFixed(2)},${m.lon.toFixed(2)}`;
            const marker = L.marker([m.lat, m.lon], {
                icon: createMarkerIcon(event, m.count)
            }).addTo(map);

            const popupContent = buildPopup(event, m.count, m.ports || []);
            marker.bindPopup(popupContent);

            // Calculate remaining TTL
            const expiresAt = new Date(m.expires_at).getTime();
            const remaining = Math.max(expiresAt - Date.now(), 1000);
            const timeout = setTimeout(() => removeMarker(key), remaining);

            markers.set(key, {
                marker: marker,
                timeout: timeout,
                event: event,
                count: m.count,
                ports: m.ports || [],
                expiresAt: expiresAt
            });
        });
    }

    // WebSocket connection
    function connect() {
        const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        const wsUrl = `${protocol}//${window.location.host}/ws`;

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

    // Periodic cleanup of expired markers (backup to TTL timers)
    setInterval(function() {
        const now = Date.now();
        markers.forEach(function(entry, key) {
            if (entry.expiresAt && entry.expiresAt < now) {
                removeMarker(key);
            }
        });
    }, 10000);

})();
