/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

(function attachDKSTActivityLabel(global) {
    const KNOWN_TOOL_TITLES = {
        get_current_time: 'Get Current Time',
        get_current_location: 'Get Current Location',
        get_user_location: 'Get Current Location',
        execute_command: 'Execute Command',
        computer_observe: 'Observe Screen',
        computer_list_apps: 'List Applications',
        computer_launch_app: 'Launch Application',
        computer_switch_app: 'Switch Application',
        computer_click: 'Click',
        computer_type: 'Type Text',
        computer_key: 'Press Key',
        computer_scroll: 'Scroll',
        search_web: 'Search Web',
        search_web_multi: 'Search Web',
        web_search: 'Search Web',
        web_source: 'Web Source',
        namu_wiki: 'Namu Wiki',
        naver_search: 'Naver Search',
        read_web_page: 'Read Web Page',
        open_url: 'Read Web Page',
        read_buffered_source: 'Read Buffered Source',
        search_memory: 'Search Memory',
        memory_search: 'Search Memory',
        read_memory: 'Read Memory',
        delete_memory: 'Delete Memory',
        list_skills: 'List Skills',
        read_skill: 'Read Skill',
        create_user_skill: 'Create Skill',
        attach_image: 'Attach Image',
        show_file_in_chat: 'Show File in Chat'
    };

    function compactInline(text, maxChars = 48) {
        const clean = String(text || '').replace(/\s+/g, ' ').trim();
        if (!clean) return '';
        const chars = Array.from(clean);
        if (chars.length <= maxChars) return clean;
        return `${chars.slice(0, Math.max(1, maxChars - 1)).join('').trimEnd()}…`;
    }

    function compactUrl(rawUrl) {
        const value = String(rawUrl || '').trim();
        if (!value) return '';
        try {
            const parsed = new URL(value);
            const path = parsed.pathname && parsed.pathname !== '/' ? parsed.pathname : '';
            return compactInline(`${parsed.hostname}${path}`, 36);
        } catch (_) {
            return compactInline(value, 36);
        }
    }

    function pickArgValue(args, keys) {
        if (!args || typeof args !== 'object') return '';
        for (const key of keys) {
            const val = args[key];
            if (typeof val === 'string' && val.trim()) return val.trim();
            if (typeof val === 'number' && Number.isFinite(val)) return String(val);
        }
        if (Array.isArray(args.queries)) {
            const first = args.queries.find((q) => typeof q === 'string' && q.trim());
            if (first) return first.trim();
        }
        return '';
    }

    function formatToolTitle(toolName = '') {
        const cleaned = String(toolName || '').trim();
        if (!cleaned) return '';
        const normalized = cleaned.toLowerCase();
        if (KNOWN_TOOL_TITLES[normalized]) {
            return KNOWN_TOOL_TITLES[normalized];
        }
        return cleaned
            .replace(/^mcp__[^_]+__/i, '')
            .replace(/[_-]+/g, ' ')
            .replace(/\s+/g, ' ')
            .trim()
            .replace(/\b\w/g, (ch) => ch.toUpperCase());
    }

    function describeSkillActivity(skills, language = 'ko') {
        const ko = String(language || 'ko').toLowerCase().startsWith('ko');
        const names = Array.isArray(skills)
            ? skills
                .map((s) => String(s?.display_name || s?.name || s?.namespace || '').trim())
                .filter(Boolean)
            : [];
        if (!names.length) {
            return 'Skill...';
        }
        const head = compactInline(names[0], 32);
        const rest = names.length > 1
            ? (ko ? ` 외 ${names.length - 1}개` : ` +${names.length - 1}`)
            : '';
        return `Skill: ${head}${rest}...`;
    }

    function describeToolActivity(toolName = '', args = null, language = 'ko') {
        const normalized = String(toolName || '').trim().toLowerCase();
        const title = formatToolTitle(toolName) || (String(language || 'ko').toLowerCase().startsWith('ko') ? '도구 실행' : 'Tool');
        const query = compactInline(pickArgValue(args, ['query', 'keyword', 'title', 'input', 'prompt', 'text']), 36);
        const url = compactUrl(pickArgValue(args, ['url']));
        const sourceId = compactInline(pickArgValue(args, ['source_id']), 28);
        const command = compactInline(pickArgValue(args, ['command']), 36);
        const namespace = compactInline(pickArgValue(args, ['namespace']), 32);
        const skillId = compactInline(pickArgValue(args, ['skill_id']), 32);
        const appName = compactInline(pickArgValue(args, ['app', 'app_name', 'name']), 28);
        const filePath = compactInline(pickArgValue(args, ['path', 'file_path', 'image_path']), 36);

        let detail = '';
        if (normalized === 'read_web_page' || normalized === 'open_url') {
            detail = url;
        } else if (normalized === 'read_buffered_source') {
            detail = query || sourceId;
        } else if (normalized === 'execute_command') {
            detail = command;
        } else if (normalized === 'show_file_in_chat' || normalized === 'attach_image') {
            detail = filePath || url;
        } else if (normalized === 'read_skill') {
            detail = namespace;
        } else if (normalized === 'create_user_skill') {
            detail = skillId;
        } else if (normalized === 'computer_launch_app' || normalized === 'computer_switch_app') {
            detail = appName;
        } else {
            detail = query || url || command || filePath || namespace || appName;
        }

        return detail ? `${title}: ${detail}...` : `${title}...`;
    }

    function describeDesktopTaskActivity(task, language = 'ko') {
        const ko = String(language || 'ko').toLowerCase().startsWith('ko');
        const steps = Array.isArray(task?.steps) ? task.steps : [];
        const activeStep = steps.find((step) => step && step.status === 'in_progress');
        if (activeStep?.title) {
            return `${compactInline(activeStep.title, 44)}...`;
        }
        if (task?.goal) {
            return `${compactInline(task.goal, 44)}...`;
        }
        return ko ? '작업 진행 중...' : 'Working...';
    }

    function describePostToolActivity(language = 'ko', toolName = '') {
        const ko = String(language || 'ko').toLowerCase().startsWith('ko');
        const title = formatToolTitle(toolName);
        if (title) {
            return ko ? `${title} 결과 처리 중...` : `Analyzing ${title}...`;
        }
        return ko ? '답변 정리 중...' : 'Preparing response...';
    }

    function formatLiveActivityLabel({
        phase = 'preparing',
        summary = '',
        durationText = '',
        preparingLabel = '답변 준비 중',
        readingLabel = '입력 읽는 중',
        thinkingLabel = '생각 중',
        workingLabel = '작업 중'
    } = {}) {
        const cleanSummary = compactInline(summary, 72);
        const cleanDuration = String(durationText || '').trim();
        if (cleanSummary) {
            return cleanDuration ? `${cleanSummary} · ${cleanDuration}` : cleanSummary;
        }
        let prefix = thinkingLabel;
        if (phase === 'preparing') prefix = preparingLabel;
        else if (phase === 'reading') prefix = readingLabel;
        else if (phase === 'working') prefix = workingLabel;
        return cleanDuration ? `${prefix} ${cleanDuration}` : prefix;
    }

    global.DKSTActivityLabel = {
        compactInline,
        formatToolTitle,
        describeSkillActivity,
        describeToolActivity,
        describeDesktopTaskActivity,
        describePostToolActivity,
        formatLiveActivityLabel
    };
})(typeof window !== 'undefined' ? window : globalThis);
