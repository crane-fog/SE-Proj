import { createRouter, createWebHistory } from "vue-router";
import { setUnauthorizedHandler } from "../api/client";
import { authState, fetchSession } from "../stores/auth";
const Chat = () => import("../views/Chat.vue");
const Incidents = () => import("../views/Incidents.vue");
const Login = () => import("../views/Login.vue");
const Manifests = () => import("../views/Manifests.vue");
const Memories = () => import("../views/Memories.vue");
const Overview = () => import("../views/Overview.vue");
const Settings = () => import("../views/Settings.vue");

function safeRedirectTarget(raw: unknown): string {
    if (
        typeof raw === "string" &&
        raw.startsWith("/") &&
        !raw.startsWith("//") &&
        !raw.startsWith("/login")
    ) {
        return raw;
    }
    return "/overview";
}

const router = createRouter({
    history: createWebHistory(),
    routes: [
        {
            path: "/",
            redirect: "/overview",
        },
        {
            path: "/login",
            name: "login",
            component: Login,
            meta: { public: true, title: "登录" },
        },
        {
            path: "/overview",
            name: "overview",
            component: Overview,
            meta: { title: "节点管理" },
        },
        {
            path: "/manifests",
            name: "manifests",
            component: Manifests,
            meta: { title: "基线管理" },
        },
        {
            path: "/incidents",
            name: "incidents",
            component: Incidents,
            meta: { title: "故障与审批" },
        },
        {
            path: "/chat",
            name: "chat",
            component: Chat,
            meta: { title: "排障对话" },
        },
        {
            path: "/memories",
            name: "memories",
            component: Memories,
            meta: { title: "记忆管理" },
        },
        {
            path: "/settings",
            name: "settings",
            component: Settings,
            meta: { title: "系统设置" },
        },
        {
            path: "/:pathMatch(.*)*",
            redirect: "/overview",
        },
    ],
});

router.beforeEach(async (to) => {
    if (!authState.checked) {
        await fetchSession();
    }

    if (to.meta.public) {
        if (authState.user) {
            return safeRedirectTarget(to.query.redirect);
        }
        return true;
    }

    if (!authState.user) {
        return {
            path: "/login",
            query:
                to.fullPath && to.fullPath !== "/overview"
                    ? { redirect: to.fullPath }
                    : undefined,
        };
    }

    return true;
});

router.afterEach((to) => {
    const title = typeof to.meta.title === "string" ? to.meta.title : "";
    document.title = title ? `${title}` : "Simple Ops";
});

setUnauthorizedHandler(async () => {
    const current = router.currentRoute.value;
    if (current.meta.public) {
        return;
    }
    const user = await fetchSession(true);
    if (!user && !router.currentRoute.value.meta.public) {
        const target = router.currentRoute.value.fullPath;
        await router.replace({
            path: "/login",
            query:
                target && target !== "/overview"
                    ? { redirect: target }
                    : undefined,
        });
    }
});

export default router;
