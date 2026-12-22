use std::{
    path::{Path, PathBuf},
    sync::Arc,
};

use agent_builtin_tools::builtin_tool_definitions;
use agent_core::{
    ModelSelection, RunResolveContext, SkillReadRequest, SkillResource, SkillSnapshot, Workspace,
    WorkspaceContext, WorkspaceResolver,
};
use agent_runtime::{ChatProvider, RunConfig, RunError, ToolHandler, ToolResult};
use agent_store::SqliteRunStore;
use agent_tool_registry::{ToolCatalog, ToolDescriptor};
use async_trait::async_trait;
use danmo_agent::{
    AgentError, EmbeddedAgent, ProviderPreparation, RunProviderFactory, SkillProvider,
};
use model_client::{AuthStyle, Credential, LlmClient, ProviderModelMetadata, Resolver};
use model_types::{ChatRequest, ChatResponse, GenerationOptions, ModelProfile, Tool};
use serde_json::{json, Value};
use tokio_util::sync::CancellationToken;

use crate::{
    film_settings,
    gate::{run_story_gate, StoryCatalog, StoryGateRequest},
    gate_stages::{compile_spatial, run_direction_gate, run_direction_intent_gate},
    previz_render,
    templates::{read_template_source, template_source},
};

#[derive(Clone)]
pub struct StoryLlmConfig {
    pub provider_id: String,
    pub model_id: String,
    pub base_url: String,
    pub api_key: String,
}

pub const BLUEPRINT_MAX_STEPS: usize = 160;
pub const BLUEPRINT_SYSTEM_PROMPT: &str = "You author the Film episode blueprint in this session. Follow the current turn user message. Read the granted skill, edit the current artifacts, and run the granted tools. Do not approve or accept.";

pub fn story_tool_grants() -> Vec<String> {
    vec![
        "read_file".into(),
        "write".into(),
        "edit".into(),
        "artifacts_write_many".into(),
        "story_brief".into(),
        "gate_story".into(),
        "template_list".into(),
        "read_skill".into(),
    ]
}

pub fn direction_tool_grants() -> Vec<String> {
    vec![
        "read_file".into(),
        "write".into(),
        "edit".into(),
        "artifacts_write_many".into(),
        "story_brief".into(),
        "gate_direction".into(),
        "compile_spatial".into(),
        "template_list".into(),
        "read_skill".into(),
    ]
}

pub struct StoryAgent {
    pub agent: EmbeddedAgent,
}

struct LocalWorkspace {
    context: WorkspaceContext,
}

impl Workspace for LocalWorkspace {
    fn context(&self) -> &WorkspaceContext {
        &self.context
    }
    fn resolve_path(&self, path: &str, _mutable: bool) -> Result<PathBuf, String> {
        resolve_under(&self.context.root, path)
    }
}

struct StaticWorkspaceResolver {
    root: PathBuf,
}

impl WorkspaceResolver for StaticWorkspaceResolver {
    fn resolve(&self, _context: &RunResolveContext) -> Option<Arc<dyn Workspace>> {
        Some(Arc::new(LocalWorkspace {
            context: WorkspaceContext {
                root: self.root.clone(),
            },
        }))
    }
}

struct FileSkillProvider {
    root: PathBuf,
}

#[async_trait]
impl SkillProvider for FileSkillProvider {
    async fn resolve(&self, context: &RunResolveContext) -> Result<SkillSnapshot, AgentError> {
        let skills = [
            (
                "film-story",
                "Author Film story artifacts from the artifact templates, then run the story gate.",
            ),
            (
                "film-direction",
                "Author shot intent, compile spatial geometry, then run the direction gate.",
            ),
            (
                "film-previz",
                "Render the optional white-model guide for one approved shot group.",
            ),
        ]
        .into_iter()
        .filter(|(id, _)| {
            context.skill_grants.iter().any(|grant| grant == id)
                && self.root.join(id).join("SKILL.md").exists()
        })
        .map(|(id, description)| agent_core::SkillDescriptor {
            id: id.into(),
            path: format!("{id}/SKILL.md"),
            name: id.into(),
            description: description.into(),
            tool_ids: match id {
                "film-previz" => vec![
                    "read_file".into(),
                    "write".into(),
                    "edit".into(),
                    "previz_handoff".into(),
                    "previz_render".into(),
                ],
                "film-direction" => direction_tool_grants()
                    .into_iter()
                    .filter(|tool| tool != "read_skill")
                    .collect(),
                _ => story_tool_grants()
                    .into_iter()
                    .filter(|tool| tool != "read_skill")
                    .collect(),
            },
        })
        .collect::<Vec<_>>();
        if skills.is_empty() {
            return Ok(SkillSnapshot::default());
        }
        Ok(SkillSnapshot {
            skills,
            tool_bindings: vec![],
            spec_version: 1,
            spec_hash: "film-authoring-t1".into(),
        })
    }

    async fn read(&self, request: SkillReadRequest) -> Result<SkillResource, AgentError> {
        let skill_id = request.path.split('/').next().unwrap_or("");
        if !request
            .scope
            .skill_grants
            .iter()
            .any(|grant| grant == skill_id)
        {
            return Err(AgentError::InvalidRun(format!(
                "skill {skill_id} is not granted for this turn"
            )));
        }
        let mut path = self.root.join(&request.path);
        // `read_skill` names a skill's body by its id, which is a directory here.
        if path.is_dir() {
            path.push("SKILL.md");
        }
        let content = std::fs::read_to_string(&path)
            .map_err(|error| AgentError::InvalidRun(error.to_string()))?;
        Ok(SkillResource { content })
    }
}

/// Which model each blueprint stage uses, and the log scope for its calls.
#[derive(Clone)]
pub struct ProviderRouting {
    pub default: StoryLlmConfig,
    pub stages: std::collections::BTreeMap<String, StoryLlmConfig>,
    pub operation: String,
    pub episode_id: String,
    pub run_id: String,
}

impl ProviderRouting {
    pub fn single(llm: StoryLlmConfig, operation: &str, episode_id: &str) -> Self {
        Self {
            default: llm,
            stages: Default::default(),
            operation: operation.into(),
            episode_id: episode_id.into(),
            run_id: format!("{operation}_{}", uuid::Uuid::new_v4().simple()),
        }
    }

    fn for_stage(&self, stage: &str) -> &StoryLlmConfig {
        self.stages.get(stage).unwrap_or(&self.default)
    }
}

struct StoryProviderFactory {
    routing: ProviderRouting,
}

#[async_trait]
impl RunProviderFactory for StoryProviderFactory {
    async fn provider_for(
        &self,
        run: &agent_core::SubmitRun,
        _snapshot: Option<&Value>,
    ) -> Result<ProviderPreparation, AgentError> {
        let stage = session_stage(&run.external_session_id);
        let config = self.routing.for_stage(stage);
        if config.api_key.trim().is_empty() && config.provider_id != "danmo-make" {
            return Err(AgentError::Provider(
                "story LLM API key is not configured".into(),
            ));
        }
        let (metadata_value, options, auth_style) = film_settings::saved_chat_resolve(
            &config.provider_id,
            &config.model_id,
            &config.base_url,
        )
        .map_err(AgentError::Provider)?;
        let (context_window, max_output_tokens) =
            film_settings::chat_model_limits(&metadata_value).map_err(AgentError::Provider)?;
        let max_input_tokens = metadata_value
            .pointer("/model/limit/input")
            .and_then(Value::as_u64)
            .filter(|value| *value > 0)
            .unwrap_or(context_window);
        let supports_tools = metadata_value
            .pointer("/model/capabilities/tool_call")
            .and_then(Value::as_bool);
        let supports_vision = metadata_value
            .pointer("/model/modalities/input")
            .and_then(Value::as_array)
            .is_some_and(|items| {
                items.iter().any(|item| {
                    item.as_str()
                        .is_some_and(|value| value == "image" || value.starts_with("image/"))
                })
            });
        let metadata: ProviderModelMetadata = serde_json::from_value(metadata_value)
            .map_err(|error| AgentError::Provider(format!("saved model metadata: {error}")))?;
        let resolved = Resolver::builtin()
            .resolve_metadata(metadata, options)
            .map_err(|error| AgentError::Provider(error.to_string()))?;
        let mut builder = LlmClient::builder(resolved);
        if !config.api_key.trim().is_empty() {
            builder = builder.credential(chat_credential(auth_style, &config.api_key));
        }
        let client = builder
            .build()
            .map_err(|error| AgentError::Provider(error.to_string()))?;
        Ok(ProviderPreparation {
            provider: Arc::new(StoryChatProvider {
                client,
                provider_id: config.provider_id.clone(),
                model: format!("{}/{}", config.provider_id, config.model_id),
                operation: self.routing.operation.clone(),
                episode_id: self.routing.episode_id.clone(),
                run_id: self.routing.run_id.clone(),
                stage: stage.to_string(),
            }),
            profile: ModelProfile {
                context_window,
                max_input_tokens,
                max_output_tokens,
                supports_vision,
                supports_tools,
                ..Default::default()
            },
            generation: GenerationOptions::default(),
            snapshot: None,
        })
    }
}

fn chat_credential(auth_style: AuthStyle, api_key: &str) -> Credential {
    match auth_style {
        AuthStyle::XApiKey => Credential::x_api_key(api_key.to_string()),
        AuthStyle::XGoogApiKey => Credential::x_goog_api_key(api_key.to_string()),
        AuthStyle::Bearer => Credential::bearer(api_key.to_string()),
    }
}

struct StoryChatProvider {
    client: LlmClient,
    provider_id: String,
    model: String,
    operation: String,
    episode_id: String,
    run_id: String,
    stage: String,
}

#[async_trait]
impl ChatProvider for StoryChatProvider {
    async fn chat(
        &self,
        request: ChatRequest,
        cancellation: CancellationToken,
    ) -> Result<ChatResponse, RunError> {
        let started = std::time::Instant::now();
        let messages = request.messages.len();
        let outcome = self
            .client
            .chat_cancellable(request, &cancellation)
            .await
            .map_err(|error| RunError::Llm(error.to_string()));
        let mut call = json!({
            "kind": "llm",
            "operation": self.operation,
            "provider": self.provider_id,
            "model": self.model,
            "episode_id": self.episode_id,
            "run_id": self.run_id,
            "step": self.stage,
            "duration_ms": started.elapsed().as_millis() as i64,
            "request": {"messages": messages},
        });
        match &outcome {
            Ok(response) => {
                let usage = response.usage.clone().unwrap_or_default();
                call["status"] = json!("completed");
                call["input_tokens"] = json!(usage.input_tokens);
                call["output_tokens"] = json!(usage.output_tokens);
                call["cache_read_tokens"] = json!(usage.cache_read_tokens);
                call["cache_creation_tokens"] = json!(usage.cache_write_tokens);
                call["response"] = json!({"tool_calls": response.tool_calls.len()});
            }
            Err(error) => {
                call["status"] = json!("failed");
                call["error"] = json!(error.to_string());
            }
        }
        let _ = crate::logs::append(call);
        outcome
    }
}

#[derive(Clone, Default)]
pub struct FilmToolContext {
    pub episode_id: String,
    pub catalog: Value,
    pub source_lock: Value,
    /// Log scope for gate calls; set from the agent's provider routing.
    pub operation: String,
    pub run_id: String,
}

struct JsonTool {
    name: &'static str,
    description: &'static str,
    parameters: Value,
    workspace: PathBuf,
    film: FilmToolContext,
}

impl JsonTool {
    fn log_gate(&self, context: &agent_core::ToolContext, arguments: &Value, result: &Value) {
        if self.film.run_id.is_empty() {
            return;
        }
        let findings = result
            .get("findings")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        let count = |blocking: bool| {
            findings
                .iter()
                .filter(|row| row.get("blocking").and_then(Value::as_bool) == Some(blocking))
                .count()
        };
        let craft = findings
            .iter()
            .filter(|row| {
                row.get("rule")
                    .and_then(Value::as_str)
                    .is_some_and(|rule| rule.starts_with("craft."))
            })
            .count();
        let _ = crate::logs::append(json!({
            "kind": "gate",
            "operation": self.film.operation,
            "episode_id": self.film.episode_id,
            "run_id": self.film.run_id,
            "step": session_stage(&context.session_id),
            "gate": self.name,
            "phase": arguments.get("phase").and_then(Value::as_str).unwrap_or(""),
            "status": "completed",
            "blocking": result.get("blocking").and_then(Value::as_bool).unwrap_or(false),
            "blocking_findings": count(true),
            "minor_findings": count(false),
            "craft_findings": craft,
        }));
    }

    fn apply_source_lock(&self, pipeline: &mut Value) {
        for key in [
            "schema_version",
            "contract_version",
            "script_id",
            "source_hash",
            "target_duration_sec",
            "speech_chars_per_sec",
            "scene_index",
        ] {
            if let Some(value) = self.film.source_lock.get(key) {
                pipeline[key] = value.clone();
            }
        }
    }
}

#[async_trait]
impl ToolHandler for JsonTool {
    fn name(&self) -> &str {
        self.name
    }
    fn schema(&self) -> Tool {
        Tool {
            name: self.name.into(),
            description: Some(self.description.into()),
            parameters: self.parameters.clone(),
        }
    }
    async fn execute(
        &self,
        arguments: Value,
        context: &agent_core::ToolContext,
        _cancellation: CancellationToken,
    ) -> Result<ToolResult, RunError> {
        let content = match self.name {
            "template_list" => read_template_source(&template_source()).map_err(RunError::Tool)?,
            "artifacts_write_many" => {
                let result = crate::brief::write_many(&self.workspace, &arguments)
                    .map_err(RunError::Tool)?;
                serde_json::to_string_pretty(&result)
                    .map_err(|error| RunError::Tool(error.to_string()))?
            }
            "story_brief" => {
                let mut pipeline =
                    crate::artifacts::load_workspace(&self.workspace).map_err(RunError::Tool)?;
                self.apply_source_lock(&mut pipeline);
                serde_json::to_string(&crate::brief::story_brief(&pipeline))
                    .map_err(|error| RunError::Tool(error.to_string()))?
            }
            "gate_story" | "gate_direction" => {
                if self.name == "gate_story" {
                    crate::artifacts::resolve_occurrence_speakers(&self.workspace)
                        .map_err(RunError::Tool)?;
                }
                let pipeline =
                    crate::artifacts::load_workspace(&self.workspace).map_err(RunError::Tool)?;
                let mut pipeline = pipeline;
                self.apply_source_lock(&mut pipeline);
                // Always the server's locked copy: a model-chosen file would be
                // gated as if it were the script.
                let source_text = std::fs::read_to_string(self.workspace.join("script.txt"))
                    .map_err(|error| RunError::Tool(error.to_string()))?;
                let result = if self.name == "gate_direction" {
                    {
                        crate::gate_stages::fill_compiled_spatial(&mut pipeline);
                        if arguments.get("phase").and_then(Value::as_str) == Some("intent") {
                            json!(run_direction_intent_gate(&pipeline, &source_text))
                        } else {
                            json!(run_direction_gate(&pipeline, &source_text))
                        }
                    }
                } else {
                    let request = StoryGateRequest {
                        pipeline,
                        source_text,
                        catalog: StoryCatalog::from_value(&self.film.catalog),
                        episode_id: self.film.episode_id.clone(),
                    };
                    json!(run_story_gate(&request))
                };
                self.log_gate(context, &arguments, &result);
                serde_json::to_string_pretty(&result)
                    .map_err(|error| RunError::Tool(error.to_string()))?
            }
            "previz_handoff" => {
                let context = read_previz_context(&self.workspace).map_err(RunError::Tool)?;
                let episode_id = context
                    .get("episode_id")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                let output_size = context
                    .get("output_size")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                let packet =
                    crate::previz_handoff::live(episode_id, output_size).map_err(RunError::Tool)?;
                serde_json::to_string_pretty(&packet)
                    .map_err(|error| RunError::Tool(error.to_string()))?
            }
            "previz_render" => {
                let context = read_previz_context(&self.workspace).map_err(RunError::Tool)?;
                let group_id = context
                    .get("group_id")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                let result = previz_render::render_group(&self.workspace, group_id)
                    .map_err(RunError::Tool)?;
                serde_json::to_string_pretty(&result)
                    .map_err(|error| RunError::Tool(error.to_string()))?
            }
            "compile_spatial" => {
                let mut pipeline =
                    crate::artifacts::load_workspace(&self.workspace).map_err(RunError::Tool)?;
                self.apply_source_lock(&mut pipeline);
                let compiled = compile_spatial(&mut pipeline).map_err(RunError::Tool)?;
                crate::artifacts::write_workspace(&self.workspace, &pipeline)
                    .map_err(RunError::Tool)?;
                serde_json::to_string_pretty(&compiled)
                    .map_err(|error| RunError::Tool(error.to_string()))?
            }
            other => return Err(RunError::Tool(format!("unknown tool {other}"))),
        };
        Ok(ToolResult {
            content,
            parts: vec![],
            meta: json!({}),
        })
    }
}

pub fn build_story_agent(
    store_path: &Path,
    workspace: PathBuf,
    skills_root: PathBuf,
    routing: ProviderRouting,
    mut film: FilmToolContext,
) -> Result<StoryAgent, String> {
    film.operation = routing.operation.clone();
    film.run_id = routing.run_id.clone();
    if let Some(parent) = store_path.parent() {
        std::fs::create_dir_all(parent).map_err(|error| error.to_string())?;
    }
    let store = SqliteRunStore::open(store_path).map_err(|error| error.to_string())?;
    let tools = ToolCatalog::default();
    for (descriptor, handler) in builtin_tool_definitions() {
        tools
            .register_handler(descriptor, handler)
            .map_err(|error| error.to_string())?;
    }
    register_json_tool(
        &tools,
        "template_list",
        "Return the Film templates",
        json!({"type":"object","properties":{}}),
        workspace.clone(),
        film.clone(),
    )?;
    register_json_tool(
        &tools,
        "artifacts_write_many",
        "Write several template JSON files under artifacts/ or entities/ in one call, then report whether the workspace still loads",
        json!({
            "type":"object",
            "properties":{
                "files":{
                    "type":"array",
                    "items":{
                        "type":"object",
                        "properties":{
                            "path":{"type":"string"},
                            "content":{"type":"object"},
                            "merge":{"type":"boolean","description":"Patch only the given top-level fields of an existing file"}
                        },
                        "required":["path","content"]
                    }
                }
            },
            "required":["files"]
        }),
        workspace.clone(),
        film.clone(),
    )?;
    register_json_tool(
        &tools,
        "story_brief",
        "Return the locked story as one compact table: registry names and looks, per-scene beats, dialogue/action occurrences, SceneSpace anchor ids, and the current shot table",
        json!({"type":"object","properties":{}}),
        workspace.clone(),
        film.clone(),
    )?;
    register_json_tool(
        &tools,
        "gate_story",
        "Run the deterministic story gate against the session artifact files",
        json!({"type":"object","properties":{}}),
        workspace.clone(),
        film.clone(),
    )?;
    register_json_tool(
        &tools,
        "gate_direction",
        "Run the deterministic direction gate against the session artifact files",
        json!({
            "type":"object",
            "properties":{
                "phase":{"type":"string","enum":["intent","execution"]}
            }
        }),
        workspace.clone(),
        film.clone(),
    )?;
    register_json_tool(
        &tools,
        "compile_spatial",
        "Compile shot spatial geometry, write derived shot state, and return the locked spatial table",
        json!({
            "type":"object",
            "properties":{}
        }),
        workspace.clone(),
        film.clone(),
    )?;
    register_json_tool(
        &tools,
        "previz_handoff",
        "Read the live previz_handoff.v1 packet for this episode",
        json!({"type":"object","properties":{}}),
        workspace.clone(),
        film.clone(),
    )?;
    register_json_tool(
        &tools,
        "previz_render",
        "Render the prepared shot_config into the group workdir and return projection, frame, and YAVG checks",
        json!({"type":"object","properties":{}}),
        workspace.clone(),
        film.clone(),
    )?;
    let config = RunConfig {
        permission_mode: "auto".into(),
        auto_approve: true,
        max_steps: BLUEPRINT_MAX_STEPS,
        ..Default::default()
    };
    let agent = EmbeddedAgent::with_config(
        Arc::new(store),
        Arc::new(StoryProviderFactory { routing }),
        Arc::new(tools),
        config,
    )
    .with_workspace_resolver(Arc::new(StaticWorkspaceResolver { root: workspace }))
    .with_skill_provider(Arc::new(FileSkillProvider { root: skills_root }));
    Ok(StoryAgent { agent })
}

fn register_json_tool(
    tools: &ToolCatalog,
    name: &'static str,
    description: &'static str,
    parameters: Value,
    workspace: PathBuf,
    film: FilmToolContext,
) -> Result<(), String> {
    let handler = Arc::new(JsonTool {
        name,
        description,
        parameters: parameters.clone(),
        workspace,
        film,
    });
    let descriptor = ToolDescriptor {
        id: name.into(),
        name: name.into(),
        description: description.into(),
        parameters,
        risk_level: "low".into(),
        kind: agent_core::ToolKind::Read,
        access: vec![],
        trust: agent_core::ToolTrust::TrustedLocal,
        executor_url: format!("local://{name}"),
        scope: String::new(),
        version: 1,
        enabled: true,
        source: "film".into(),
    };
    tools
        .register_handler(descriptor, handler)
        .map_err(|error| error.to_string())?;
    Ok(())
}

fn read_previz_context(workspace: &Path) -> Result<Value, String> {
    let path = workspace.join("previz-context.json");
    let bytes = std::fs::read(&path).map_err(|error| format!("previz context missing: {error}"))?;
    serde_json::from_slice(&bytes).map_err(|error| error.to_string())
}

fn resolve_under(root: &Path, path: &str) -> Result<PathBuf, String> {
    let candidate = if Path::new(path).is_absolute() {
        PathBuf::from(path)
    } else {
        root.join(path)
    };
    let normalized = candidate.canonicalize().unwrap_or(candidate.clone());
    let root = root.canonicalize().unwrap_or_else(|_| root.to_path_buf());
    if !normalized.starts_with(&root) && !candidate.starts_with(root) {
        return Err(format!("path escapes workspace: {path}"));
    }
    Ok(candidate)
}

/// Every blueprint turn runs in its own session. The embedded agent replays the
/// whole session history on each model call, so a shared session made later
/// turns (and every reparse of the episode) pay for all earlier turns. Stages
/// hand off through the artifact files and `story_brief`, and a fresh session
/// also makes the review turns an independent read.
pub fn blueprint_session_id(episode_id: &str, stage: &str) -> String {
    let nonce = uuid::Uuid::new_v4().simple().to_string();
    format!("blueprint-{episode_id}-{stage}-{}", &nonce[..12])
}

pub fn session_stage(session_id: &str) -> &'static str {
    [
        "story_review",
        "story",
        "direction_intent",
        "direction_execution",
        "direction_review",
        "previz",
    ]
    .into_iter()
    .find(|stage| {
        session_id.contains(&format!("-{stage}-")) || session_id.starts_with(&format!("{stage}-"))
    })
    .unwrap_or("")
}

fn blueprint_submit(
    workspace: &str,
    episode_id: &str,
    stage: &str,
    goal: &str,
    llm: &StoryLlmConfig,
) -> agent_core::SubmitRun {
    agent_core::SubmitRun {
        command_id: uuid::Uuid::new_v4().to_string(),
        external_session_id: blueprint_session_id(episode_id, stage),
        external_turn_id: uuid::Uuid::new_v4().to_string(),
        parent_run_id: String::new(),
        agent_id: "film-story".into(),
        agent_mode: "agent".into(),
        model: ModelSelection::new(llm.provider_id.clone(), llm.model_id.clone()),
        generation: GenerationOptions::default(),
        project_id: workspace.into(),
        skill_grants: vec!["film-story".into()],
        plan_mode: false,
        goal: goal.into(),
        attachments: vec![],
        system_prompt: BLUEPRINT_SYSTEM_PROMPT.into(),
        runtime_environment: String::new(),
        checkpoint: String::new(),
        checkpoint_todos: vec![],
        checkpoint_file_changes: vec![],
        context: format!("workspace={workspace}; episode_id={episode_id}"),
        max_steps: BLUEPRINT_MAX_STEPS,
        tool_grants: story_tool_grants(),
        turn_path: vec![],
    }
}

pub fn story_submit(
    workspace: &str,
    episode_id: &str,
    goal: &str,
    llm: &StoryLlmConfig,
) -> agent_core::SubmitRun {
    blueprint_submit(workspace, episode_id, "story", goal, llm)
}

fn direction_stage_submit(
    workspace: &str,
    episode_id: &str,
    stage: &str,
    goal: &str,
    llm: &StoryLlmConfig,
) -> agent_core::SubmitRun {
    let mut submit = blueprint_submit(workspace, episode_id, stage, goal, llm);
    submit.agent_id = "film-direction".into();
    submit.skill_grants = vec!["film-direction".into()];
    submit.tool_grants = direction_tool_grants();
    submit
}

pub fn direction_submit(
    workspace: &str,
    episode_id: &str,
    goal: &str,
    llm: &StoryLlmConfig,
) -> agent_core::SubmitRun {
    direction_stage_submit(workspace, episode_id, "direction_intent", goal, llm)
}

pub fn direction_execution_submit(
    workspace: &str,
    episode_id: &str,
    goal: &str,
    llm: &StoryLlmConfig,
) -> agent_core::SubmitRun {
    direction_stage_submit(workspace, episode_id, "direction_execution", goal, llm)
}

pub fn story_review_submit(
    workspace: &str,
    episode_id: &str,
    goal: &str,
    llm: &StoryLlmConfig,
) -> agent_core::SubmitRun {
    blueprint_submit(workspace, episode_id, "story_review", goal, llm)
}

pub fn direction_review_submit(
    workspace: &str,
    episode_id: &str,
    goal: &str,
    llm: &StoryLlmConfig,
) -> agent_core::SubmitRun {
    direction_stage_submit(workspace, episode_id, "direction_review", goal, llm)
}

pub fn previz_submit(
    workspace: &str,
    episode_id: &str,
    group_id: &str,
    goal: &str,
    llm: &StoryLlmConfig,
) -> agent_core::SubmitRun {
    let mut submit = blueprint_submit(workspace, episode_id, "previz", goal, llm);
    submit.external_session_id = format!("previz-{episode_id}-{group_id}");
    submit.agent_id = "film-previz".into();
    submit.skill_grants = vec!["film-previz".into()];
    submit.system_prompt = "You execute the embedded film-previz skill for one approved shot group. Read the live handoff, call previz_render, and write validation.json. Do not change locked camera, SceneSpace, story, or approval. The server binds the guide after you return. Binding is not acceptance. Do not submit paid generation.".into();
    submit.tool_grants = vec![
        "read_file".into(),
        "write".into(),
        "edit".into(),
        "previz_handoff".into(),
        "previz_render".into(),
        "read_skill".into(),
    ];
    submit.context = format!("workspace={workspace}; episode_id={episode_id}; group_id={group_id}");
    submit
}

#[cfg(test)]
mod tests {
    use super::*;

    fn llm() -> StoryLlmConfig {
        StoryLlmConfig {
            provider_id: "dashscope".into(),
            model_id: "qwen4-max".into(),
            base_url: "https://example.test/v1".into(),
            api_key: String::new(),
        }
    }

    #[test]
    fn blueprint_turns_grant_one_stage() {
        let story = story_submit("/tmp/ep", "ep1", "story", &llm());
        let story_review = story_review_submit("/tmp/ep", "ep1", "story review", &llm());
        let direction = direction_submit("/tmp/ep", "ep1", "direction", &llm());
        let direction_execution =
            direction_execution_submit("/tmp/ep", "ep1", "direction execution", &llm());
        let direction_review =
            direction_review_submit("/tmp/ep", "ep1", "direction review", &llm());
        let sessions = [
            &story.external_session_id,
            &story_review.external_session_id,
            &direction.external_session_id,
            &direction_execution.external_session_id,
            &direction_review.external_session_id,
        ];
        for (index, session) in sessions.iter().enumerate() {
            assert!(session.starts_with("blueprint-ep1-"));
            assert!(
                !sessions[index + 1..].contains(session),
                "turns share a session"
            );
        }
        assert_eq!(session_stage(&story.external_session_id), "story");
        assert_eq!(
            session_stage(&story_review.external_session_id),
            "story_review"
        );
        assert_eq!(
            session_stage(&direction.external_session_id),
            "direction_intent"
        );
        assert_eq!(
            session_stage(&direction_execution.external_session_id),
            "direction_execution"
        );
        assert_eq!(
            session_stage(&direction_review.external_session_id),
            "direction_review"
        );
        assert_ne!(story.external_turn_id, direction.external_turn_id);
        assert_ne!(
            direction.external_turn_id,
            direction_execution.external_turn_id
        );
        assert_eq!(direction_execution.skill_grants, vec!["film-direction"]);
        assert!(direction_execution
            .tool_grants
            .iter()
            .any(|tool| tool == "compile_spatial"));
        assert_ne!(story_review.external_turn_id, story.external_turn_id);
        assert_ne!(
            direction_review.external_turn_id,
            direction.external_turn_id
        );
        assert_eq!(story.skill_grants, vec!["film-story"]);
        assert_eq!(story_review.skill_grants, vec!["film-story"]);
        assert_eq!(direction.skill_grants, vec!["film-direction"]);
        assert_eq!(direction_review.skill_grants, vec!["film-direction"]);
        assert!(story_review.tool_grants.iter().any(|tool| tool == "write"));
        assert!(story_review
            .tool_grants
            .iter()
            .any(|tool| tool == "gate_story"));
        assert!(!story_review
            .tool_grants
            .iter()
            .any(|tool| tool == "gate_direction"));
        assert!(direction_review
            .tool_grants
            .iter()
            .any(|tool| tool == "compile_spatial"));
        assert!(direction_review
            .tool_grants
            .iter()
            .any(|tool| tool == "gate_direction"));
        assert_eq!(story.system_prompt, story_review.system_prompt);
        assert_eq!(story.system_prompt, direction.system_prompt);
        assert_eq!(story.system_prompt, direction_review.system_prompt);
        assert_eq!(story.system_prompt, BLUEPRINT_SYSTEM_PROMPT);
        assert!(!story
            .tool_grants
            .iter()
            .any(|tool| tool == "compile_spatial"));
        assert!(direction
            .tool_grants
            .iter()
            .any(|tool| tool == "compile_spatial"));
        assert!(direction
            .tool_grants
            .iter()
            .any(|tool| tool == "template_list"));
        assert!(story.tool_grants.iter().any(|tool| tool == "gate_story"));
        assert!(!story
            .tool_grants
            .iter()
            .any(|tool| tool == "gate_direction"));
        assert!(direction
            .tool_grants
            .iter()
            .any(|tool| tool == "gate_direction"));
        assert!(!direction
            .tool_grants
            .iter()
            .any(|tool| tool == "gate_story"));
    }

    #[test]
    fn film_tool_names_match_openai_function_name_contract() {
        let previz = previz_submit("/tmp/ep", "ep1", "SG001", "render", &llm());
        for name in story_tool_grants()
            .into_iter()
            .chain(direction_tool_grants())
            .chain(previz.tool_grants)
        {
            assert!(
                !name.is_empty()
                    && name
                        .chars()
                        .all(|ch| ch.is_ascii_alphanumeric() || ch == '_' || ch == '-'),
                "invalid provider function name: {name}"
            );
        }
    }

    #[tokio::test]
    async fn read_skill_takes_a_bare_skill_id() {
        let provider = FileSkillProvider {
            root: PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("skills"),
        };
        let read = |path: &str| {
            provider.read(SkillReadRequest {
                scope: RunResolveContext {
                    skill_grants: vec!["film-story".into()],
                    ..Default::default()
                },
                path: path.into(),
            })
        };
        let body = read("film-story").await.expect("bare id").content;
        assert_eq!(
            body,
            read("film-story/SKILL.md").await.expect("file").content
        );
        assert!(read("film-direction").await.is_err(), "not granted");
    }

    #[tokio::test]
    async fn gates_ignore_a_script_path_from_the_model() {
        let workspace =
            std::env::temp_dir().join(format!("film-gate-{}", uuid::Uuid::new_v4().simple()));
        std::fs::create_dir_all(&workspace).expect("workspace");
        std::fs::write(workspace.join("script.txt"), "内景 房间 夜\n周敏：走吧。\n")
            .expect("script");
        std::fs::write(workspace.join("pipeline.json"), "{}").expect("index");
        for name in ["gate_story", "gate_direction"] {
            let tool = JsonTool {
                name,
                description: "",
                parameters: json!({}),
                workspace: workspace.clone(),
                film: FilmToolContext::default(),
            };
            let run = |arguments: Value| async {
                tool.execute(arguments, &Default::default(), CancellationToken::new())
                    .await
                    .expect(name)
                    .content
            };
            assert_eq!(
                run(json!({"source_path": "artifacts/story.json"})).await,
                run(json!({})).await
            );
        }
        let _ = std::fs::remove_dir_all(workspace);
    }
}
