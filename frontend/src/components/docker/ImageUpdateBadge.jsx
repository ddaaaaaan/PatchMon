import {
	AlertTriangle,
	ArrowUpCircle,
	CircleDot,
	HelpCircle,
} from "lucide-react";

const KIND_STYLES = {
	major: {
		label: "Major",
		className: "bg-red-100 text-red-800 dark:bg-red-900 dark:text-red-200",
		Icon: ArrowUpCircle,
	},
	minor: {
		label: "Minor",
		className:
			"bg-yellow-100 text-yellow-800 dark:bg-yellow-900 dark:text-yellow-200",
		Icon: ArrowUpCircle,
	},
	patch: {
		label: "Patch",
		className:
			"bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-200",
		Icon: ArrowUpCircle,
	},
	digest: {
		label: "New digest",
		className: "bg-blue-100 text-blue-800 dark:bg-blue-900 dark:text-blue-200",
		Icon: CircleDot,
	},
};

const LAST_ERROR_HINTS = {
	auth: "Registry requires authentication - add credentials in Settings → Integrations → Docker",
	not_found: "Repository or tag not found in the registry",
	rate_limited: "Registry rate limit hit - will retry on the next check",
	unsupported: "No registry to check (locally built image or unknown host)",
	transient: "Temporary registry error - will retry on the next check",
};

/**
 * Update status badge for a Docker image, classified by update kind
 * (major/minor/patch/digest) from the registry version check.
 */
export function ImageUpdateBadge({
	updateKind,
	availableTag,
	hasUpdates,
	lastError,
}) {
	const base =
		"inline-flex items-center px-2.5 py-0.5 rounded text-xs font-medium";

	const kind = KIND_STYLES[updateKind];
	if (kind) {
		const { label, className, Icon } = kind;
		return (
			<span
				className={`${base} ${className}`}
				title={availableTag ? `Update available: ${availableTag}` : label}
			>
				<Icon className="h-3 w-3 mr-1" />
				{label}
				{updateKind !== "digest" && availableTag && (
					<span className="ml-1 font-normal opacity-90">→ {availableTag}</span>
				)}
			</span>
		);
	}

	if (hasUpdates) {
		// Update row without a kind classification (agent-reported legacy row)
		return (
			<span
				className={`${base} bg-yellow-100 text-yellow-800 dark:bg-yellow-900 dark:text-yellow-200`}
			>
				<AlertTriangle className="h-3 w-3 mr-1" />
				Available
			</span>
		);
	}

	if (lastError) {
		return (
			<span
				className={`${base} bg-secondary-100 text-secondary-600 dark:bg-secondary-700 dark:text-secondary-300`}
				title={LAST_ERROR_HINTS[lastError] || `Check failed: ${lastError}`}
			>
				<HelpCircle className="h-3 w-3 mr-1" />
				Unknown
			</span>
		);
	}

	return (
		<span
			className={`${base} bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-200`}
		>
			Up to date
		</span>
	);
}

export default ImageUpdateBadge;
