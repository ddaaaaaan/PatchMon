import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useState } from "react";
import api from "../../utils/api";

/**
 * Registry credentials management for the Docker image version check, plus
 * a manual "Check now" trigger. Rendered inside Settings → Integrations →
 * Docker. Secrets are write-only: the API never returns them.
 */
export function DockerRegistrySettings() {
	const queryClient = useQueryClient();
	const [form, setForm] = useState({
		name: "",
		url: "",
		username: "",
		secret: "",
	});
	const [formError, setFormError] = useState("");
	const [checkMessage, setCheckMessage] = useState("");

	const { data, isLoading } = useQuery({
		queryKey: ["docker", "registries"],
		queryFn: async () => {
			const response = await api.get("/docker/registries");
			return response.data;
		},
	});
	const registries = data?.registries || [];

	const createMutation = useMutation({
		mutationFn: (body) => api.post("/docker/registries", body),
		onSuccess: () => {
			setForm({ name: "", url: "", username: "", secret: "" });
			setFormError("");
			queryClient.invalidateQueries({ queryKey: ["docker", "registries"] });
		},
		onError: (error) => {
			setFormError(
				error.response?.data?.error || "Failed to add registry credentials",
			);
		},
	});

	const deleteMutation = useMutation({
		mutationFn: (id) => api.delete(`/docker/registries/${id}`),
		onSuccess: () =>
			queryClient.invalidateQueries({ queryKey: ["docker", "registries"] }),
	});

	const checkMutation = useMutation({
		mutationFn: () => api.post("/docker/updates/check"),
		onSuccess: (response) => {
			setCheckMessage(
				response.data?.message || "Registry version check queued",
			);
			setTimeout(() => setCheckMessage(""), 5000);
		},
		onError: (error) => {
			setCheckMessage(
				error.response?.data?.error || "Failed to queue registry check",
			);
			setTimeout(() => setCheckMessage(""), 5000);
		},
	});

	const submit = (e) => {
		e.preventDefault();
		if (!form.name || !form.url) {
			setFormError("Name and registry URL are required");
			return;
		}
		createMutation.mutate(form);
	};

	return (
		<div className="bg-white dark:bg-secondary-800 border border-secondary-200 dark:border-secondary-700 rounded-lg p-4 md:p-6">
			<div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 mb-4">
				<div className="flex items-center gap-3 min-w-0">
					<div className="w-10 h-10 bg-primary-100 dark:bg-primary-900 rounded-lg flex items-center justify-center flex-shrink-0">
						<KeyRound className="h-5 w-5 text-primary-600 dark:text-primary-400" />
					</div>
					<div className="min-w-0">
						<h4 className="text-sm md:text-base font-semibold text-secondary-900 dark:text-white">
							Image Version Check
						</h4>
						<p className="text-xs md:text-sm text-secondary-600 dark:text-white">
							Runs every 6 hours. Add registry credentials for private images
							and higher Docker Hub rate limits.
						</p>
					</div>
				</div>
				<button
					type="button"
					onClick={() => checkMutation.mutate()}
					disabled={checkMutation.isPending}
					className="btn-outline flex items-center gap-2 text-sm whitespace-nowrap"
				>
					<RefreshCw
						className={`h-4 w-4 ${checkMutation.isPending ? "animate-spin" : ""}`}
					/>
					Check now
				</button>
			</div>
			{checkMessage && (
				<p className="text-xs text-primary-700 dark:text-primary-300 mb-3">
					{checkMessage}
				</p>
			)}

			{/* Existing credentials */}
			{isLoading ? (
				<p className="text-sm text-secondary-500 dark:text-secondary-300">
					Loading…
				</p>
			) : registries.length > 0 ? (
				<ul className="divide-y divide-secondary-200 dark:divide-secondary-700 mb-4">
					{registries.map((reg) => (
						<li
							key={reg.id}
							className="py-2 flex items-center justify-between gap-3"
						>
							<div className="min-w-0">
								<p className="text-sm font-medium text-secondary-900 dark:text-white truncate">
									{reg.name}
								</p>
								<p className="text-xs text-secondary-500 dark:text-secondary-300 font-mono truncate">
									{reg.url}
									{reg.username ? ` · ${reg.username}` : ""}
									{reg.has_secret ? " · secret set" : " · no secret"}
								</p>
							</div>
							<button
								type="button"
								onClick={() => deleteMutation.mutate(reg.id)}
								className="text-red-600 hover:text-red-900 dark:text-red-400 dark:hover:text-red-300 flex-shrink-0"
								title="Delete credentials"
							>
								<Trash2 className="h-4 w-4" />
							</button>
						</li>
					))}
				</ul>
			) : (
				<p className="text-sm text-secondary-500 dark:text-secondary-300 mb-4">
					No registry credentials configured. Public images are checked
					anonymously.
				</p>
			)}

			{/* Add credentials */}
			<form
				onSubmit={submit}
				className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-2"
			>
				<input
					type="text"
					placeholder="Name (e.g. hub)"
					value={form.name}
					onChange={(e) => setForm({ ...form, name: e.target.value })}
					className="block w-full px-3 py-2 text-sm border-secondary-300 dark:border-secondary-600 rounded-md bg-white dark:bg-secondary-700 text-secondary-900 dark:text-white"
				/>
				<input
					type="text"
					placeholder="Registry host (e.g. ghcr.io)"
					value={form.url}
					onChange={(e) => setForm({ ...form, url: e.target.value })}
					className="block w-full px-3 py-2 text-sm border-secondary-300 dark:border-secondary-600 rounded-md bg-white dark:bg-secondary-700 text-secondary-900 dark:text-white"
				/>
				<input
					type="text"
					placeholder="Username"
					autoComplete="off"
					value={form.username}
					onChange={(e) => setForm({ ...form, username: e.target.value })}
					className="block w-full px-3 py-2 text-sm border-secondary-300 dark:border-secondary-600 rounded-md bg-white dark:bg-secondary-700 text-secondary-900 dark:text-white"
				/>
				<input
					type="password"
					placeholder="Token / password"
					autoComplete="new-password"
					value={form.secret}
					onChange={(e) => setForm({ ...form, secret: e.target.value })}
					className="block w-full px-3 py-2 text-sm border-secondary-300 dark:border-secondary-600 rounded-md bg-white dark:bg-secondary-700 text-secondary-900 dark:text-white"
				/>
				<button
					type="submit"
					disabled={createMutation.isPending}
					className="btn-primary flex items-center justify-center gap-2 text-sm"
				>
					<Plus className="h-4 w-4" />
					Add
				</button>
			</form>
			{formError && (
				<p className="text-xs text-red-600 dark:text-red-400 mt-2">
					{formError}
				</p>
			)}
		</div>
	);
}

export default DockerRegistrySettings;
