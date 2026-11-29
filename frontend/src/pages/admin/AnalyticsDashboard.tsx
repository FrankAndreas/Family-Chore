import React, { useEffect, useState, useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { Navigate } from 'react-router-dom';
import { useUser } from '../../context/UserContext';
import {
    BarChart, Bar, XAxis, YAxis, CartesianGrid, Tooltip, Legend, ResponsiveContainer,
    PieChart, Pie, Cell
} from 'recharts';
import type { WeeklyStats, DistributionStat, HeatmapResponse, AnalyticsSummary } from '../../api';
import { getWeeklyStats, getPointsDistribution, getHeatmapData, getAnalyticsSummary } from '../../api';
import { SkeletonLoader } from '../../components/SkeletonLoader';
import { useToast } from '../../context/ToastContext';
import StatCards from '../../components/StatCards';
import Heatmap from '../../components/Heatmap';
import TimeRangeSelector from '../../components/TimeRangeSelector';
import { chartTheme } from '../../chartColors';
import { CARD, PAGE, PAGE_HEADER, PAGE_SUBTITLE, PAGE_TITLE_FRAME, SHIMMER, TITLE_TEXT } from '../../ui';

const CHART_CARD = `${CARD} flex min-h-[400px] flex-col p-6 max-md:min-h-[350px]`;
const CHART_TITLE = 'mb-6 flex items-center gap-2 text-xl font-bold text-ink';
const SECTION_TITLE = 'flex items-center gap-2 text-xl font-bold text-ink';
const INITIAL_HEATMAP_DAYS = 30;

// Custom Tooltip for Pie Chart (declared outside the component so it isn't recreated on every render)
// eslint-disable-next-line @typescript-eslint/no-explicit-any
const CustomPieTooltip = ({ active, payload }: { active?: boolean; payload?: any[] }) => {
    const { t } = useTranslation();
    if (active && payload && payload.length) {
        const data = payload[0].payload;
        return (
            <div className="max-w-[90vw] rounded-lg border border-line bg-surface-strong p-2.5 whitespace-normal shadow-card backdrop-blur-glass">
                <p className="mb-1 font-semibold text-ink">{`${data.name}`}</p>
                <p className="text-sm text-muted">{`${t('analytics.points')}: ${data.value}`}</p>
                <p className="text-sm text-muted">{`${data.roleName}`}</p>
            </div>
        );
    }
    return null;
};

const AnalyticsDashboard: React.FC = () => {
    const { t } = useTranslation();
    const { currentUser } = useUser();
    const [weeklyData, setWeeklyData] = useState<WeeklyStats[]>([]);
    const [distributionData, setDistributionData] = useState<DistributionStat[]>([]);
    const [heatmapData, setHeatmapData] = useState<HeatmapResponse | null>(null);
    const [summaryData, setSummaryData] = useState<AnalyticsSummary | null>(null);
    const [heatmapDays, setHeatmapDays] = useState(INITIAL_HEATMAP_DAYS);
    const [loading, setLoading] = useState(true);
    const [heatmapLoading, setHeatmapLoading] = useState(false);
    const { showToast } = useToast();

    const isAdmin = currentUser.role.name === 'Admin';

    useEffect(() => {
        if (!isAdmin) return;
        let ignore = false;
        Promise.all([
            getWeeklyStats(),
            getPointsDistribution(),
            getHeatmapData(INITIAL_HEATMAP_DAYS),
            getAnalyticsSummary(),
        ])
            .then(([weeklyRes, distRes, heatmapRes, summaryRes]) => {
                if (ignore) return;
                setWeeklyData(weeklyRes.data);
                setDistributionData(distRes.data);
                setHeatmapData(heatmapRes.data);
                setSummaryData(summaryRes.data);
            })
            .catch((err) => {
                console.error("Failed to load analytics", err);
                if (!ignore) showToast(t('common.error_loading'), 'error');
            })
            .finally(() => {
                if (!ignore) setLoading(false);
            });
        return () => {
            ignore = true;
        };
    }, [isAdmin, showToast, t]);

    const handleTimeRangeChange = useCallback(async (days: number) => {
        setHeatmapDays(days);
        setHeatmapLoading(true);
        try {
            const res = await getHeatmapData(days);
            setHeatmapData(res.data);
        } catch (err) {
            console.error("Failed to reload heatmap", err);
            showToast(t('common.error_loading'), 'error');
        } finally {
            setHeatmapLoading(false);
        }
    }, [showToast, t]);

    if (!isAdmin) {
        return <Navigate to="/dashboard" replace />;
    }

    if (loading) {
        return (
            <div className={`${PAGE} pb-8`}>
                <header className={PAGE_HEADER}>
                    <SkeletonLoader type="title" className="mb-2" />
                    <SkeletonLoader type="text" className="w-64" />
                </header>

                {/* Summary Stat Cards */}
                <div className="mb-8 grid grid-cols-[repeat(auto-fit,minmax(240px,1fr))] gap-8">
                    <SkeletonLoader type="card" count={4} />
                </div>

                <div className="mt-6 grid grid-cols-[repeat(auto-fit,minmax(300px,1fr))] gap-6 max-md:grid-cols-1">
                    <div className={CHART_CARD}>
                        <SkeletonLoader type="title" className="mb-4" />
                        <SkeletonLoader type="card" className="h-full min-h-[300px]" />
                    </div>
                </div>
            </div>
        );
    }

    // Recharts puts each entry's fields on its slice as SVG attributes: a field named role became an invalid ARIA role
    const pieData = distributionData.map(({ role, ...rest }) => ({ ...rest, roleName: role }));

    // The theme's colours for axes, grid and tooltip, read at render time (a theme change re-renders the page)
    const chart = chartTheme();

    // Extract unique user names from weekly data keys (excluding 'date') for BarChart lines
    const allKeys = weeklyData.reduce((keys, entry) => {
        Object.keys(entry).forEach(k => {
            if (k !== 'date' && !keys.includes(k)) {
                keys.push(k);
            }
        });
        return keys;
    }, [] as string[]);

    return (
        <div className={`${PAGE} pb-8`}>
            <header className={PAGE_HEADER}>
                <h1 className={PAGE_TITLE_FRAME}><span aria-hidden="true">📊</span> <span className={TITLE_TEXT}>{t('analytics.title')}</span></h1>
                <p className={PAGE_SUBTITLE}>{t('analytics.subtitle')}</p>
            </header>

            {/* Summary Stat Cards */}
            <StatCards summary={summaryData} />

            <div className="mt-6 grid grid-cols-[repeat(auto-fit,minmax(300px,1fr))] gap-6 max-md:grid-cols-1">
                {/* Weekly Activity Chart */}
                <div className={CHART_CARD}>
                    <h2 className={CHART_TITLE}>📅 {t('analytics.weekly_activity')}</h2>
                    <div className="relative min-h-[300px] w-full flex-1">
                        <ResponsiveContainer width="100%" height="100%">
                            <BarChart
                                data={weeklyData}
                                margin={{ top: 20, right: 30, left: 20, bottom: 5 }}
                            >
                                <CartesianGrid strokeDasharray="3 3" vertical={false} stroke={chart.grid} />
                                <XAxis dataKey="date" stroke={chart.axis} tick={{ fill: chart.axis, fontSize: 12 }} />
                                <YAxis stroke={chart.axis} tick={{ fill: chart.axis, fontSize: 12 }} />
                                <Tooltip
                                    contentStyle={{ backgroundColor: chart.tooltip, borderColor: chart.grid, color: chart.text, backdropFilter: chart.blur }}
                                    labelStyle={{ color: chart.text }}
                                    itemStyle={{ color: chart.text }}
                                    cursor={{ fill: chart.cursor }}
                                />
                                <Legend formatter={(value) => <span style={{ color: chart.text }}>{value}</span>} />
                                {allKeys.map((key, index) => (
                                    <Bar
                                        key={key}
                                        dataKey={key}
                                        stackId="a"
                                        fill={chart.series[index % chart.series.length]}
                                        name={key}
                                        animationDuration={1500}
                                    />
                                ))}
                            </BarChart>
                        </ResponsiveContainer>
                    </div>
                </div>

                {/* Fairness / Distribution Chart */}
                <div className={CHART_CARD}>
                    <h2 className={CHART_TITLE}>⚖️ {t('analytics.fairness_distribution')}</h2>
                    <div className="relative min-h-[300px] w-full flex-1">
                        <ResponsiveContainer width="100%" height="100%">
                            <PieChart>
                                <Pie
                                    data={pieData}
                                    cx="50%"
                                    cy="50%"
                                    labelLine={false}
                                    label={({ name, percent, x, y, textAnchor }) => (
                                        <text x={x} y={y} textAnchor={textAnchor} dominantBaseline="central" fill={chart.text} fontSize={12}>
                                            {`${name} ${(percent ? percent * 100 : 0).toFixed(0)}%`}
                                        </text>
                                    )}
                                    outerRadius={100}
                                    fill={chart.series[0]}
                                    dataKey="value"
                                    animationDuration={1500}
                                >
                                    {pieData.map((_entry, index) => (
                                        <Cell key={`cell-${index}`} fill={chart.series[index % chart.series.length]} />
                                    ))}
                                </Pie>
                                <Tooltip content={<CustomPieTooltip />} />
                            </PieChart>
                        </ResponsiveContainer>
                    </div>
                </div>
            </div>

            {/* Family Progress Heatmap */}
            {heatmapData && heatmapData.users.length === 0 && (
                <section className="mt-8">
                    <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
                        <h2 className={SECTION_TITLE}>
                            🗓️ {t('analytics.family_heatmap', { days: heatmapDays })}
                        </h2>
                        <TimeRangeSelector
                            selectedDays={heatmapDays}
                            onChange={handleTimeRangeChange}
                        />
                    </div>
                    <div className={`${CARD} p-8 text-center text-muted`}>
                        <p>{t('analytics.no_tasks')}</p>
                    </div>
                </section>
            )}
            {heatmapData && heatmapData.users.length > 0 && (
                <section className="mt-8">
                    <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
                        <h2 className={SECTION_TITLE}>
                            🗓️ {t('analytics.family_heatmap', { days: heatmapDays, defaultValue: 'Family Progress (Last {{days}} Days)' })}
                        </h2>
                        <TimeRangeSelector
                            selectedDays={heatmapDays}
                            onChange={handleTimeRangeChange}
                        />
                    </div>
                    {heatmapLoading ? (
                        <div className={`${CARD} flex min-h-[300px] items-center justify-center`}>
                            <div className="w-full p-8">
                                <SkeletonLoader type="title" className="mb-4" />
                                <div className="flex gap-2">
                                    {Array.from({ length: 12 }).map((_, i) => (
                                        <div key={i} className="flex flex-col gap-2">
                                            {Array.from({ length: 7 }).map((_, j) => (
                                                <div key={j} className={`h-[15px] w-[15px] rounded ${SHIMMER}`} />
                                            ))}
                                        </div>
                                    ))}
                                </div>
                            </div>
                        </div>
                    ) : (
                        <div className="grid grid-cols-[repeat(auto-fit,minmax(320px,1fr))] gap-4 overflow-x-auto">
                            {heatmapData.users.map(user => (
                                <Heatmap
                                    key={user.user_id}
                                    nickname={user.nickname}
                                    userId={user.user_id}
                                    days={user.days}
                                />
                            ))}
                        </div>
                    )}
                </section>
            )}
        </div>
    );
};

export default AnalyticsDashboard;
