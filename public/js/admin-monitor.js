(function () {
	'use strict';

	const panel = document.getElementById('live-processes');
	const get = id => panel.querySelector('#' + id);
	const pause = get('process-pause');
	const refresh = get('process-refresh');
	const pauseLabel = pause.textContent;
	let paused = false;
	let previous;
	let timer;
	let request;

	const memory = bytes => (bytes / 1048576).toFixed(1) + ' MiB';
	const percent = cpu => cpu == null ? '–' : cpu.toFixed(1) + '%';
	const byCPU = (a, b) => (b.cpu ?? -1) - (a.cpu ?? -1) || b.rss - a.rss;
	const identity = p => p.pid + ':' + p.start;

	function duration(seconds) {
		const minutes = Math.floor(seconds / 60);
		return [Math.floor(minutes / 60), minutes % 60, Math.floor(seconds % 60)]
			.map(n => String(n).padStart(2, '0')).join(':');
	}

	function row(body, ...values) {
		const tr = body.insertRow();
		for (const value of values) {
			tr.insertCell().textContent = value;
		}
		return tr;
	}

	function render(sample) {
		const processes = sample.processes;
		const main = processes[0];
		const elapsed = previous && sample.uptime - previous.uptime;
		const groups = new Map();
		let totalRSS = 0;
		let gitCount = 0;
		let gitCPU = 0;
		for (const p of processes) {
			totalRSS += p.rss;
			// Linux procfs expresses start times in hundredths of a second.
			p.age = Math.max(0, sample.uptime - p.start / 100);
			const before = previous?.times.get(identity(p)) ?? (p.age <= elapsed ? 0 : null);
			if (elapsed > 0 && before != null && p.cpuSeconds >= before) {
				p.cpu = 100 * (p.cpuSeconds - before) / elapsed;
			}
			if (!p.git) continue;
			gitCount++;
			const group = groups.get(p.name) || {name: p.name, count: 0, cpu: 0, rss: 0};
			group.count++;
			group.rss += p.rss;
			group.cpu = group.cpu == null || p.cpu == null ? null : group.cpu + p.cpu;
			gitCPU = gitCPU == null || p.cpu == null ? null : gitCPU + p.cpu;
			groups.set(p.name, group);
		}
		previous = {uptime: sample.uptime, times: new Map(processes.map(p => [identity(p), p.cpuSeconds]))};

		get('gogs-cpu').textContent = percent(main.cpu);
		get('git-cpu').textContent = percent(gitCPU);
		get('total-rss').textContent = memory(totalRSS);
		get('child-count').textContent = processes.length - 1;
		get('git-count').textContent = gitCount;
		get('goroutines').textContent = sample.goroutines;
		const summary = get('git-summary');
		summary.style.display = groups.size ? '' : 'none';
		const totals = summary.tBodies[0];
		totals.replaceChildren();
		for (const g of Array.from(groups.values()).sort(byCPU)) {
			row(totals, g.name, g.count, percent(g.cpu), memory(g.rss));
		}

		const body = get('process-list').tBodies[0];
		const expanded = new Set(Array.from(body.querySelectorAll('button[aria-expanded="true"]'), b => b.id));
		const focus = body.contains(document.activeElement) && document.activeElement.id;
		body.replaceChildren();
		for (const p of processes.sort(byCPU)) {
			const tr = row(body, p.pid, '', percent(p.cpu), memory(p.rss), duration(p.age), p.repository || '–');
			const button = document.createElement('button');
			button.type = 'button';
			button.className = 'ui compact basic small button';
			button.setAttribute('aria-label', p.name + ' (PID ' + p.pid + ')');
			button.id = 'pid-' + p.pid + '-' + p.start;
			tr.cells[1].append(button);
			const details = row(body, 'PPID ' + p.parent + ' · ' + p.command + '\n' + (p.directory || '–'));
			const cell = details.cells[0];
			cell.colSpan = 6;
			cell.style.cssText = 'white-space:pre-wrap;overflow-wrap:anywhere;font-family:monospace';
			function toggle(open) {
				details.hidden = !open;
				button.setAttribute('aria-expanded', String(open));
				button.textContent = (open ? '▾ ' : '▸ ') + p.name;
			}
			toggle(expanded.has(button.id));
			button.onclick = () => toggle(details.hidden);
		}
		if (focus) document.getElementById(focus)?.focus({preventScroll: true});
		get('process-time').textContent = new Date().toLocaleTimeString();
		get('process-data').hidden = false;
		get('process-error').hidden = true;
	}

	function stop() {
		clearTimeout(timer);
		request?.abort();
		request = null;
		refresh.disabled = false;
		previous = null;
	}

	async function update() {
		clearTimeout(timer);
		if (request || document.hidden) return;
		const controller = new AbortController();
		request = controller;
		refresh.disabled = true;
		try {
			const response = await fetch(panel.dataset.url, {
				cache: 'no-store', redirect: 'error', signal: controller.signal
			});
			if (!response.ok) throw new Error(response.status);
			const sample = await response.json();
			if (!controller.signal.aborted) render(sample);
		} catch {
			if (controller.signal.aborted) return;
			previous = null;
			get('process-error').hidden = false;
			get('process-data').hidden = true;
		} finally {
			if (request === controller) {
				request = null;
				refresh.disabled = false;
				if (!paused && !document.hidden) timer = setTimeout(update, 3000);
			}
		}
	}

	pause.onclick = () => {
		paused = !paused;
		pause.textContent = paused ? pause.dataset.resume : pauseLabel;
		if (paused) {
			stop();
		} else {
			previous = null;
			update();
		}
	};
	refresh.onclick = update;
	document.addEventListener('visibilitychange', () => {
		if (document.hidden) stop();
		else if (!paused) update();
	});
	window.addEventListener('pagehide', stop);
	window.addEventListener('pageshow', event => {
		if (event.persisted && !paused) update();
	});
	update();
})();
