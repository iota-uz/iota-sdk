(() => {
	'use strict';

	if (window.iotaCharts) return;

	const factories = new Map([
		['abbreviatedCurrency', (locale, currency) => value => window.formatCurrency(value, locale) + ' ' + currency],
		['fullCurrency', (locale, currency) => value => Math.round(value).toLocaleString(locale) + ' ' + currency],
		['count', locale => value => Math.round(value).toLocaleString(locale)],
		['labeledCount', (locale, label) => value => Math.round(value).toLocaleString(locale) + ' ' + label],
		['percentage', decimals => value => value.toFixed(decimals) + '%'],
		['conditionalCurrency', (locale, currency, threshold) => value => (
			(value >= threshold ? window.formatCurrency(value, locale) : Math.round(value).toLocaleString(locale)) + ' ' + currency
		)],
	]);

	function registerCallback(name, factory) {
		if (typeof name !== 'string' || !name || typeof factory !== 'function' || factories.has(name)) {
			throw new Error(`Invalid or duplicate chart callback: ${name}`);
		}
		factories.set(name, factory);
	}

	function callback(reference) {
		if (!Array.isArray(reference)) return undefined;
		const [name, ...args] = reference;
		const factory = factories.get(name);
		if (factory) return factory(...args);
		console.warn(`Unknown chart callback: ${name}`);
	}

	window.iotaCharts = Object.freeze({ registerCallback, callback });

	function reportError(error) {
		console.error('Chart rendering failed:', error);
	}

	function disposeChart(container) {
		const chart = container.__apexChart;
		if (!chart) return;
		// ApexCharts does not cancel its pending resize redraw in destroy().
		clearTimeout(chart.w.globals.resizeTimer);
		chart.destroy();
		container.__apexChart = null;
	}

	function createChart(container, options) {
		const hiddenSeriesNames = (chart) => {
			const globals = chart && chart.w && chart.w.globals;
			if (!globals) {
				return [];
			}
			const seriesNames = globals.seriesNames || [];
			const names = seriesNames.length > 0 ? seriesNames : (globals.labels || []);
			const hidden = new Set();
			(globals.collapsedSeriesIndices || []).forEach((index) => {
				if (names[index]) {
					hidden.add(names[index]);
				}
			});
			(globals.collapsedSeries || []).forEach((series) => {
				if (typeof series === 'string') {
					hidden.add(series);
					return;
				}
				if (series && typeof series.name === 'string') {
					hidden.add(series.name);
				}
			});
			return Array.from(hidden);
		}

		// Charts inside the same rerender scope (e.g. the tabs of a KindTabs panel)
		// share one legend selection, so deselecting a series in one tab carries
		// over to the others instead of resetting on tab switch.
		const rerenderScope = (container) => (container && container.closest)
			? container.closest('[data-lens-rerender-scope]')
			: null;
		const readSharedHidden = (container) => {
			const scope = rerenderScope(container);
			return scope && Array.isArray(scope.__apexSharedHidden)
				? scope.__apexSharedHidden
				: null;
		}
		const writeSharedHidden = (container, names) => {
			const scope = rerenderScope(container);
			if (scope) {
				scope.__apexSharedHidden = Array.from(names);
			}
		}
		const manualLogAxisPlan = (series, base, collapsedSeriesIndices) => {
			const values = [];
			const collapsed = new Set(collapsedSeriesIndices || []);
			(series || []).forEach((entry, seriesIndex) => {
				if (collapsed.has(seriesIndex)) return;
				(entry && Array.isArray(entry.data) ? entry.data : []).forEach((point) => {
					const value = Number(point);
					if (Number.isFinite(value)) values.push(value);
				});
			});
			if (values.length === 0) return null;
			let rawMinExponent = values[0];
			let rawMaxExponent = values[0];
			for (let index = 1; index < values.length; index += 1) {
				rawMinExponent = Math.min(rawMinExponent, values[index]);
				rawMaxExponent = Math.max(rawMaxExponent, values[index]);
			}
			const minExponent = Math.floor(rawMinExponent);
			let maxExponent = Math.ceil(rawMaxExponent);
			if (maxExponent <= minExponent) maxExponent = minExponent + 1;
			const span = maxExponent - minExponent;
			let step = 1;
			while ((Math.floor(span / step) + 1) > 5) step += 1;
			const maxTickExponent = minExponent + step * Math.ceil(span / step);
			let tickAmount = Math.max(1, (maxTickExponent - minExponent) / step);
			let axisMax = maxTickExponent;
			if (step === 1) {
				let halfMax = Math.ceil(rawMaxExponent * 2) / 2;
				if (halfMax - rawMaxExponent < 0.04) halfMax += 0.5;
				if (halfMax < maxTickExponent && halfMax > minExponent) {
					axisMax = halfMax;
					step = 0.5;
					tickAmount = Math.round((halfMax - minExponent) * 2);
				}
			}
			return { scale: 'log', base: base > 1 ? base : 10, min: minExponent, max: axisMax, step, tickAmount };
		}
		const recomputeManualLogAxis = (container, chartLike) => {
			const metadata = options._sdk && options._sdk.manualLogScale;
			const chart = container && container.__apexChart;
			const chartCtx = chartLike && (chartLike.ctx || chartLike);
			const config = chartCtx && chartCtx.w && chartCtx.w.config;
			if (!metadata || !chart || !config || !Array.isArray(config.series)) return;
			const currentAxis = metadata.horizontal
				? config.xaxis
				: (Array.isArray(config.yaxis) ? config.yaxis[0] : config.yaxis);
			// Drill levels may deliberately switch back to a linear axis.
			if (!currentAxis || typeof currentAxis.min !== 'number' || typeof currentAxis.max !== 'number') return;
			const collapsed = chartCtx.w.globals.collapsedSeriesIndices || [];
			const plan = manualLogAxisPlan(config.series, metadata.base, collapsed);
			if (!plan) return;
			container.__lensAxisPlan = plan;
			if (metadata.horizontal) {
				chart.updateOptions({ xaxis: {
					...currentAxis,
					min: plan.min,
					max: plan.max,
					stepSize: plan.step,
					decimalsInFloat: 0,
				} }, false, true);
				return;
			}
			chart.updateOptions({ yaxis: [{
				...currentAxis,
				min: plan.min,
				max: plan.max,
				stepSize: plan.step,
				tickAmount: plan.tickAmount,
				forceNiceScale: false,
				decimalsInFloat: 0,
			}] }, false, true);
		}
		const scheduleManualLogAxisRecompute = (container, chartLike) => {
			const chartCtx = chartLike && (chartLike.ctx || chartLike);
			const animations = chartCtx && chartCtx.w && chartCtx.w.config && chartCtx.w.config.chart
				? chartCtx.w.config.chart.animations
				: null;
			const dynamic = animations && animations.dynamicAnimation;
			// Native legend toggling owns an asynchronous _updateSeries render.
			// Replanning the axis before it settles races that render and can rebuild
			// the legend without its collapsed marker. Run immediately when animation
			// is disabled, otherwise just after Apex's configured dynamic transition.
			const delay = dynamic && dynamic.enabled !== false
				? Math.max(0, Number(dynamic.speed) || 350) + 32
				: 0;
			setTimeout(() => {
				if (ownsContainer()) recomputeManualLogAxis(container, container.__apexChart || chartLike);
			}, delay);
		}
		const isCircularChart = (chartCtx) => {
			const type = chartCtx && chartCtx.w && chartCtx.w.config && chartCtx.w.config.chart
				? chartCtx.w.config.chart.type
				: '';
			return type === 'pie' || type === 'donut' || type === 'polarArea';
		}
		const setCircularSeriesHidden = (chartCtx, seriesIndex, shouldHide, originalSeries) => {
			if (!isCircularChart(chartCtx)) {
				return false;
			}
			const globals = chartCtx.w && chartCtx.w.globals;
			const updateHelpers = chartCtx.updateHelpers;
			if (!globals || !updateHelpers || !Array.isArray(originalSeries)) {
				return false;
			}
			const collapsedIndices = new Set(globals.collapsedSeriesIndices || []);
			const isHidden = collapsedIndices.has(seriesIndex);
			if (isHidden === shouldHide) {
				return true;
			}
			if (shouldHide) {
				collapsedIndices.add(seriesIndex);
			} else {
				collapsedIndices.delete(seriesIndex);
			}
			const hiddenIndices = Array.from(collapsedIndices).sort((a, b) => a - b);
			globals.collapsedSeriesIndices = hiddenIndices;
			globals.collapsedSeries = hiddenIndices.map((index) => ({
				index,
				data: originalSeries[index],
			}));
			// ApexCharts 5.3 records collapsed circular indices but its internal
			// non-axis masking condition never applies them. Feed _updateSeries an
			// explicitly masked copy so the SVG geometry, total and percentages all
			// derive from the same visible set. Keep originalSeries outside Apex:
			// _updateSeries replaces w.config.series, so it cannot be our source when
			// restoring a slice or hiding several slices in succession.
			const series = originalSeries.map((value, index) => collapsedIndices.has(index) ? 0 : value);
			const animations = chartCtx.w.config.chart.animations;
			updateHelpers._updateSeries(series, Boolean(animations && animations.dynamicAnimation && animations.dynamicAnimation.enabled));
			return true;
		}
		const bindCircularLegend = (container) => {
			const type = options.chart && options.chart.type;
			if ((type !== 'pie' && type !== 'donut' && type !== 'polarArea') || container.__apexCircularLegend) {
				return;
			}
			const listener = (event) => {
				// Apex renders an SVG marker inside an HTML legend item. Walking the
				// composed event path is reliable across that namespace/realm boundary,
				// while Element.closest() can stop at the SVG root.
				const legend = (typeof event.composedPath === 'function' ? event.composedPath() : [])
					.find((node) => node && node.classList && node.classList.contains('apexcharts-legend-series'));
				if (!legend || !container.contains(legend)) {
					return;
				}
				const seriesIndex = Number.parseInt(legend.getAttribute('rel') || '', 10) - 1;
				const chart = container.__apexChart;
				const chartCtx = chart && (chart.ctx || chart);
				if (!Number.isInteger(seriesIndex) || seriesIndex < 0 || !chartCtx || !isCircularChart(chartCtx)) {
					return;
				}
				const collapsed = chartCtx.w.globals.collapsedSeriesIndices || [];
				if (collapsed.length === 0) {
					container.__apexCircularOriginalSeries = Array.from(chartCtx.w.config.series || []);
				}
				const handled = setCircularSeriesHidden(
					chartCtx,
					seriesIndex,
					!collapsed.includes(seriesIndex),
					container.__apexCircularOriginalSeries,
				);
				if (!handled) {
					return;
				}
				// Run before Apex's listener on the nested chart wrapper. Its v5.3
				// circular legend path fires a synthetic slice click (and therefore a
				// Lens drill) without ever collapsing the selected metric.
				event.preventDefault();
				event.stopImmediatePropagation();
				setTimeout(() => {
					if (!ownsContainer()) return;
					const names = hiddenSeriesNames(chartCtx);
					container.__apexHiddenSeries = names;
					writeSharedHidden(container, names);
					scheduleManualLogAxisRecompute(container, chartCtx || container.__apexChart);
				}, 0);
			};
			container.addEventListener('click', listener, true);
			container.__apexCircularLegend = listener;
		}
		const bindSharedLegend = (container) => {
			options.chart = options.chart || {};
			options.chart.events = options.chart.events || {};
			if (options.chart.events.__sdkSharedHiddenBound) {
				return;
			}
			const prevLegendClick = options.chart.events.legendClick;
			options.chart.events.legendClick = function(chartCtx, seriesIndex, opts) {
				if (typeof prevLegendClick === 'function') {
					try { prevLegendClick(chartCtx, seriesIndex, opts); } catch (e) { /* ignore */ }
				}
				// Read the resulting hidden set next tick and publish it to the shared
				// scope for sibling charts to adopt on their next render. Circular
				// charts use bindCircularLegend above; this callback handles Apex's
				// native cartesian toggle, which completes immediately after it returns.
				setTimeout(() => {
					// Read the chart that fired this click (chartCtx), not
					// container.__apexChart — a re-render may have replaced the latter
					// by the time this tick runs, which would publish the wrong set.
					if (!ownsContainer()) return;
					const names = hiddenSeriesNames(chartCtx || container.__apexChart);
					container.__apexHiddenSeries = names;
					writeSharedHidden(container, names);
					scheduleManualLogAxisRecompute(container, chartCtx || container.__apexChart);
				}, 0);
			};
			options.chart.events.__sdkSharedHiddenBound = true;
		}

		const ownsContainer = () => container.isConnected && charts.get(container) === scheduleRender;
		const renderChart = () => {
			if (!ownsContainer()) return;
			bindSharedLegend(container);
			bindCircularLegend(container);
			// Prefer the scope-shared selection (if any) so all charts in a tab group
			// stay in sync; otherwise fall back to this chart's own state.
			const sharedHidden = readSharedHidden(container);
			const hidden = new Set(sharedHidden !== null ? sharedHidden : (container.__apexHiddenSeries || []));
			if (container.__apexChart) {
				// When a shared scope exists it is the source of truth for the tab
				// group; merging the outgoing chart's own hidden set would re-hide
				// series the user un-hid elsewhere. Only fall back to it when there
				// is no shared selection.
				if (sharedHidden === null) {
					hiddenSeriesNames(container.__apexChart).forEach((name) => hidden.add(name));
				}
				disposeChart(container);
			}
			container.innerHTML = '';
			container.__apexCircularOriginalSeries = Array.isArray(options.series)
				? Array.from(options.series)
				: [];
			const chart = new ApexCharts(container, options);
			container.__apexChart = chart;
			container.__apexHiddenSeries = Array.from(hidden);
			return Promise.resolve(chart.render()).then(() => {
				if (!ownsContainer()) return;
				const globals = chart.w && chart.w.globals;
				const seriesNames = (globals && globals.seriesNames) || [];
				const names = seriesNames.length > 0 ? seriesNames : ((globals && globals.labels) || []);
				hidden.forEach((name) => {
					const index = names.indexOf(name);
					if (index < 0) {
						return;
					}
					if (globals && globals.axisCharts && typeof chart.hideSeries === 'function') {
						chart.hideSeries(name);
						return;
					}
					// Apex's public hideSeries(name) resolves an SVG seriesName attribute,
					// which circular charts do not expose. Reuse the same indexed helper
					// as their native legend click when restoring hidden slices after a
					// Lens rerender/tab switch.
					setCircularSeriesHidden(chart.ctx, index, true, container.__apexCircularOriginalSeries);
				});
				container.__apexHiddenSeries = hiddenSeriesNames(chart);
			});
		}
		// scheduleRender is the single entry point for every render trigger (initial
		// mount, both readiness passes, tab switch, fullscreen, resize/theme, and the
		// sdk:rerenderCharts event fired ~100ms after each lens panel HTMX swap). It
		// always chains the next renderChart() on the previous render's promise so
		// destroy() can never run against an unsettled ApexCharts mount, regardless of
		// which trigger fired.
		const scheduleRender = () => {
			const pending = container.__apexRenderPromise;
			container.__apexRenderPromise = Promise.resolve(pending).then(renderChart).catch(reportError);
			return container.__apexRenderPromise;
		}
		return scheduleRender;
	}

	const selector = '[data-iota-chart-options]';
	const charts = new Map();

	function eachChart(root, visit) {
		if (!(root instanceof Element)) return;
		if (root.matches(selector)) visit(root);
		root.querySelectorAll(selector).forEach(visit);
	}

	function setCallback(options, path, resolve) {
		if (!Array.isArray(path) || !path.length) return;
		let parent = options;
		for (const key of path.slice(0, -1)) {
			if (!parent || typeof parent !== 'object' || !Object.hasOwn(parent, key)) return;
			parent = parent[key];
		}
		const key = path.at(-1);
		if (!parent || typeof parent !== 'object' || !Object.hasOwn(parent, key) || parent[key] !== null) return;
		const value = resolve();
		if (value === undefined) delete parent[key];
		else parent[key] = value;
	}

	function resolveOptions(container) {
		const { options, callbacks = [], legacy = [] } = JSON.parse(container.dataset.iotaChartOptions, (key, value) =>
			key === '__proto__' || key === 'constructor' || key === 'prototype' ? undefined : value);
		const rawCallbacks = container.__iotaChartLegacy?.();
		for (const { path, reference } of callbacks) {
			setCallback(options, path, () => callback(reference));
		}
		legacy.forEach((path, index) => {
			setCallback(options, path, () => rawCallbacks?.[index]);
		});
		return options;
	}

	function mount(container) {
		if (!container.isConnected || charts.has(container)) return;
		try {
			const render = createChart(container, resolveOptions(container));
			charts.set(container, render);
			render();
			requestAnimationFrame(() => setTimeout(() => {
				if (charts.get(container) === render) render();
			}, 0));
		} catch (error) {
			reportError(error);
		}
	}

	function unmount(container) {
		if (container.isConnected || !charts.delete(container)) return;
		if (container.__apexCircularLegend) {
			container.removeEventListener('click', container.__apexCircularLegend, true);
			delete container.__apexCircularLegend;
		}
		container.__apexRenderPromise.then(() => {
			if (container.isConnected) return;
			disposeChart(container);
		}).catch(reportError);
	}

	function start() {
		const observer = new MutationObserver(records => {
			for (const { addedNodes, removedNodes } of records) {
				addedNodes.forEach(node => eachChart(node, mount));
				removedNodes.forEach(node => eachChart(node, unmount));
			}
		});
		observer.observe(document.body, { childList: true, subtree: true });
		eachChart(document.body, mount);
	}

	document.addEventListener('sdk:rerenderCharts', event => {
		const root = event.detail?.root;
		for (const [container, render] of charts) {
			if (!(root instanceof Element) || root.contains(container) || container.contains(root)) {
				render();
			}
		}
	});

	if (document.readyState === 'loading') {
		document.addEventListener('DOMContentLoaded', start, { once: true });
	} else {
		start();
	}
})();
