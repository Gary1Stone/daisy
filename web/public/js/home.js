// home.js

document.addEventListener("DOMContentLoaded", function() {
  initialize();
});

function initialize() {
    const hrs = new Date().getHours();
    let greeting = "Good evening";
    if (hrs < 10) {
        greeting = "Good morning";
    } else if (hrs < 20) {
        greeting = "Good day";
    }
    const greetingEl = document.getElementById("greeting");
    if (greetingEl) {
        greetingEl.innerHTML = greeting;
    }

    // Send long/lat to be saved
    const geoString = sessionStorage.getItem('geo');
    if (geoString) {
        let geo = JSON.parse(geoString);
        sessionStorage.removeItem("geo");
        geo.task = "save_lon_lat";

        postForm("home", geo, (reply) => {
            if (reply !== "ok") {
                toast(reply);
            }
        });
    }

    initializeSpeedChart();
    initializeNetChart();
}

function ackAlert(aid = 0) {
    const sendData = {
        task: "get_alerts", 
        aid: txt2Int(aid)
    };
    postForm("home", sendData, (html) => {
        const alertsEl = document.getElementById("alerts");
        if (alertsEl) {
            alertsEl.innerHTML = html;
        }
    });
}

function startWizard() {
    const wizkey = document.getElementById("wizkey");
    if (wizkey) {
        const selected = wizkey.value;
        if (selected) {
            window.location.href = encodeURI("wizard.html?wizkey=" + selected);
        }
    }
}

/******************************************************
 * Theme Switcher
 ******************************************************/
document.addEventListener('DOMContentLoaded', () => {
    const themeBtn = document.getElementById('theme_switcher');
    if (!themeBtn) return;

    const THEME_MAP = {
        auto:  { icon: '🌓', next: 'dark' },
        dark:  { icon: '🌙', next: 'light' },
        light: { icon: '☀️', next: 'auto' }
    };
    const STORAGE_KEY = "picoPreferredColorScheme";

    let curTheme = window.localStorage?.getItem(STORAGE_KEY) ?? 'auto';
    themeBtn.innerHTML = THEME_MAP[curTheme].icon;

    themeBtn.addEventListener('click', (e) => {
        e.preventDefault();
        
        curTheme = THEME_MAP[curTheme].next;
        window.localStorage?.setItem(STORAGE_KEY, curTheme);
        
        themeBtn.innerHTML = THEME_MAP[curTheme].icon;

        const effectiveTheme = curTheme === 'auto'
            ? (window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light")
            : curTheme;

        document.documentElement.setAttribute('data-theme', effectiveTheme);
    });
});



function initializeSpeedChart() {
    const chartElement = document.getElementById("speedChart");
    if (!chartElement) return;

    const chartData = JSON.parse(chartElement.dataset.chart);
    if (chartData.timestamps.length === 0) return;
    const opts = {
      title: "Daily Network Speed (30 Days)",
      width: 640,
      height: 300,
      // uPlot defaults to time: true on the X-axis, so no extra x-scale config is needed
      scales: {
        y: { range: [0, null] }
      },
      axes: [
        { label: "Date" },
        { label: "Speed (Mbps)" }
      ],
      series: [
        {
          label: "Date",
          value: "{YYYY}-{MM}-{DD}" // Clean date-only format in hover legend
        },
        {
          label: "Download (Mbps)",
          stroke: "#0066cc",
          width: 2,
          fill: "rgba(0, 102, 204, 0.1)",
          points: { show: true, size: 6, fill: "#0066cc" }
        },
        {
          label: "Upload (Mbps)",
          stroke: "#4eb948",
          width: 2,
          fill: "rgba(0, 102, 204, 0.1)",
          points: { show: true, size: 6, fill: "#0066cc" }
        }
      ]
    };

    new uPlot(opts, [chartData.timestamps, chartData.download, chartData.upload], chartElement);
}


function initializeNetChart() {
    const chartElement = document.getElementById("netChart");
    if (!chartElement) return;

    const chartData = JSON.parse(chartElement.dataset.chart);
    if (chartData.timestamps.length === 0) return;
    const opts = {
      title: "Daily Network Devices (30 Days)",
      width: 640,
      height: 300,
      // uPlot defaults to time: true on the X-axis, so no extra x-scale config is needed
      scales: {
        y: { range: [0, null] }
      },
      axes: [
        { label: "Date" },
        { label: "Devices" }
      ],
      series: [
        {
          label: "Date",
          value: "{YYYY}-{MM}-{DD}" // Clean date-only format in hover legend
        },
        {
          label: "WKNC",
          stroke: "#0066cc",
          width: 2,
          fill: "rgba(0, 102, 204, 0.1)",
          points: { show: true, size: 6, fill: "#0066cc" }
        },
        {
          label: "+Guest",
          stroke: "#4eb948",
          width: 2,
          fill: "rgba(110, 174, 238, 0.1)",
          points: { show: true, size: 6, fill: "#8e27b1" }
        }
      ]
    };

    new uPlot(opts, [chartData.timestamps, chartData.baseline, chartData.dhcp], chartElement);
}