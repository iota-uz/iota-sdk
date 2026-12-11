window.iotaCharts.registerCallback('fixture.drilldown', statusID => (_event, _chart, options) => {
	const count = options.w.config.series[options.seriesIndex].data[options.dataPointIndex];
	document.getElementById(statusID).textContent = 'Selected ' + count;
});
