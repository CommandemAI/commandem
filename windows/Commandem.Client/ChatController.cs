using Commandem.Contract;

namespace Commandem.Windows.Client;

public sealed class ChatController(ICommandemP2Api? api = null) : P2Controller<ChatState>(api, new())
{
    private CancellationTokenSource? turnCancellation;
    private ChatTurnRequest? lastRequest;
    private long lastRequestGeneration = -1;

    public void SetConnection(ICommandemP2Api? api)
    {
        Reset(new(), api, true);
        lock (Sync) { lastRequest = null; lastRequestGeneration = -1; }
    }

    public void SetContext(string project, string provider = "claude") => Reset(new() { Project = project, Provider = provider, SessionProject = project });

    public async Task LoadSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default)
    {
        var scope = Reset(new() { Project = project, SessionProject = project, Provider = provider, IsLoadingSessions = true });
        if (scope.Api is null) { Update(scope.Generation, s => s with { IsLoadingSessions = false }); return; }
        using var linked = Link(scope, cancellation);
        try
        {
            var access = ReadAccessAsync(scope.Api, linked.Token);
            var sessions = scope.Api.GetSessionsAsync(project, provider, linked.Token);
            await Task.WhenAll(access, sessions).ConfigureAwait(false);
            var response = await sessions.ConfigureAwait(false);
            var permissions = await access.ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            Update(scope.Generation, s => s with { Sessions = response.Sessions?.ToArray() ?? [], Access = permissions, IsLoadingSessions = false });
        }
        catch (Exception error)
        {
            Update(scope.Generation, s => s with { IsLoadingSessions = false, Error = Describe(error) });
        }
        finally { linked.Cancel(); }
    }

    public async Task SelectSessionAsync(ChatSession session, CancellationToken cancellation = default)
    {
        if (string.IsNullOrWhiteSpace(session.Id)) throw new ArgumentException("Select a session with a server identity.");
        var state = Snapshot.Value;
        var scope = Reset(state with
        {
            Provider = string.IsNullOrWhiteSpace(session.Provider) ? state.Provider : session.Provider,
            SessionProject = string.IsNullOrWhiteSpace(session.SourceProject) ? state.Project : session.SourceProject,
            SessionId = session.Id, Messages = [], HasMore = false, NextBefore = null,
            IsLoadingTranscript = true, IsLoadingSessions = false, IsSending = false, Draft = "", AttemptKey = null,
            AssistantText = "", AssistantDetails = [], Completed = false, CanRetry = false, PendingConfirmations = [], DecidingConfirmId = null, Error = null, Notice = null
        });
        if (scope.Api is null) { Update(scope.Generation, s => s with { IsLoadingTranscript = false }); return; }
        using var linked = Link(scope, cancellation);
        try
        {
            var selected = Snapshot.Value;
            var response = await scope.Api.GetSessionMessagesAsync(selected.SessionProject, session.Id, selected.Provider, cancellation: linked.Token).ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            if (response.Id != session.Id) throw new InvalidDataException("The server returned a different session transcript.");
            Update(scope.Generation, s => s with
            {
                Messages = response.Messages?.ToArray() ?? [], HasMore = response.HasMore, NextBefore = response.NextBefore,
                IsLoadingTranscript = false, Notice = response.Truncated == true ? "The server reports truncated transcript history." : null
            });
        }
        catch (Exception error) { Update(scope.Generation, s => s with { IsLoadingTranscript = false, Error = Describe(error) }); }
    }

    // Background list updates are not a new chat/context. Preserve the selected
    // transcript, draft and uncertain logical turn, and reject late contexts.
    public async Task RefreshSessionsAsync(CancellationToken cancellation = default)
    {
        var scope = Capture();
        ChatState state;
        lock (Sync)
        {
            state = Snapshot.Value;
            if (scope.Api is null || Snapshot.Generation != scope.Generation || string.IsNullOrWhiteSpace(state.Project) ||
                state.IsSending || state.IsLoadingTranscript || state.IsLoadingSessions) return;
            Update(scope.Generation, s => s with { IsLoadingSessions = true, SessionError = null });
        }
        using var linked = Link(scope, cancellation);
        async Task<MutationAccess> RefreshAccessAsync()
        {
            var permissions = await ReadAccessAsync(scope.Api, linked.Token).ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            // A failed session-list read cannot discard a fresh permission
            // refusal and leave a previously allowed UI grant in place.
            Update(scope.Generation, s => s with { Access = permissions });
            return permissions;
        }
        try
        {
            var access = RefreshAccessAsync();
            var sessions = scope.Api.GetSessionsAsync(state.Project, state.Provider, linked.Token);
            await Task.WhenAll(access, sessions).ConfigureAwait(false);
            var response = await sessions.ConfigureAwait(false);
            var permissions = await access.ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            Update(scope.Generation, s => s with
            {
                Sessions = response.Sessions?.ToArray() ?? [], Access = permissions,
                IsLoadingSessions = false, SessionError = null
            });
        }
        catch (OperationCanceledException) when (linked.IsCancellationRequested)
        {
            Update(scope.Generation, s => s with { IsLoadingSessions = false });
        }
        catch (Exception error)
        {
            Update(scope.Generation, s => s with
            {
                IsLoadingSessions = false, SessionError = Describe(error), Access = AccessAfterError(s.Access, error)
            });
        }
        finally { linked.Cancel(); }
    }

    public async Task LoadOlderAsync(CancellationToken cancellation = default)
    {
        var scope = Capture();
        ChatState state;
        lock (Sync)
        {
            state = Snapshot.Value;
            if (Snapshot.Generation != scope.Generation || !state.CanLoadOlder || scope.Api is null) return;
            Update(scope.Generation, s => s with { IsLoadingTranscript = true, Error = null });
        }
        using var linked = Link(scope, cancellation);
        try
        {
            var response = await scope.Api.GetSessionMessagesAsync(state.SessionProject, state.SessionId, state.Provider, state.NextBefore, cancellation: linked.Token).ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            if (response.Id != state.SessionId || (response.HasMore && response.NextBefore >= state.NextBefore))
                throw new InvalidDataException("The server did not return an older page of this session.");
            Update(scope.Generation, s => s with
            {
                Messages = (response.Messages ?? []).Concat(s.Messages).ToArray(), HasMore = response.HasMore,
                NextBefore = response.NextBefore, IsLoadingTranscript = false
            });
        }
        catch (Exception error) { Update(scope.Generation, s => s with { IsLoadingTranscript = false, Error = Describe(error) }); }
    }

    public void SetDraft(string text)
    {
        var scope = Capture();
        lock (Sync)
        {
            if (Snapshot.Generation != scope.Generation || Snapshot.Value.IsSending || Snapshot.Value.Draft == text) return;
            lastRequest = null;
            lastRequestGeneration = -1;
            Update(scope.Generation, s => s with { Draft = text, AttemptKey = null, CanRetry = false });
        }
    }

    // A choice is a local draft edit. Validate the exact generated message
    // reference, not its row index: older paging can prepend different rows.
    // Retired context/message callbacks must never replace a new draft.
    public bool TryUseReplyOptions(long generation, ChatMessage source, IReadOnlyList<int> indices)
    {
        RequestScope scope;
        try { scope = Capture(); }
        catch (ObjectDisposedException) { return false; }
        lock (Sync)
        {
            var snapshot = Snapshot;
            var state = snapshot.Value;
            if (scope.Api is null || snapshot.Generation != generation || scope.Generation != generation ||
                state.IsSending || state.IsLoadingTranscript || state.IsLoadingSessions || state.CanRetry ||
                state.Confirmation is not null || source.Role != "assistant" ||
                !state.Messages.Any(message => ReferenceEquals(message, source))) return false;
            var options = ReplyFormatting.ParseOptions(source.Text ?? "");
            string? text = options?.Join(indices);
            if (text is null) return false;
            SetDraft(text);
            return true;
        }
    }

    public Task SendAsync(string mode = "", string model = "", string effort = "", CancellationToken cancellation = default)
    {
        var scope = Capture();
        ChatTurnRequest request;
        lock (Sync)
        {
            var state = Snapshot.Value;
            if (Snapshot.Generation != scope.Generation || !state.CanSend || scope.Api is null) return Task.CompletedTask;
            request = new()
            {
                Project = string.IsNullOrWhiteSpace(state.SessionProject) ? state.Project : state.SessionProject,
                Agent = state.Provider, Resume = state.SessionId, Message = state.Draft,
                Mode = mode, Model = model, Effort = effort, IdempotencyKey = Guid.NewGuid().ToString("N"),
                // A default-mode turn opens the decision channel, so a tool
                // that needs permission raises a card here instead of ending
                // the turn. Other modes keep the server's plain lifecycle.
                Approve = (mode is "" or "default") ? true : (bool?)null
            };
        }
        return RunTurnAsync(scope, request, cancellation);
    }

    public Task RetryAsync(CancellationToken cancellation = default)
    {
        var scope = Capture();
        ChatTurnRequest request;
        lock (Sync)
        {
            if (scope.Api is null || Snapshot.Generation != scope.Generation || !Snapshot.Value.CanRetry ||
                Snapshot.Value.IsSending || !Snapshot.Value.Access.CanMutate || lastRequest is null || lastRequestGeneration != scope.Generation)
                return Task.CompletedTask;
            request = lastRequest;
        }
        return RunTurnAsync(scope, request, cancellation);
    }

    public void CancelReceiving()
    {
        CancellationTokenSource? owned;
        lock (Sync) owned = turnCancellation;
        try { owned?.Cancel(); }
        catch (ObjectDisposedException) { /* The same owned receive already completed. */ }
    }

    private async Task RunTurnAsync(RequestScope scope, ChatTurnRequest request, CancellationToken cancellation)
    {
        CancellationTokenSource owned;
        lock (Sync)
        {
            if (Snapshot.Generation != scope.Generation || Snapshot.Value.IsSending || scope.Api is null) return;
            owned = Link(scope, cancellation);
            turnCancellation = owned;
            lastRequest = request;
            lastRequestGeneration = scope.Generation;
            Update(scope.Generation, s => s with
            {
                IsSending = true, AssistantText = "", AssistantDetails = [], AttemptKey = request.IdempotencyKey,
                CanRetry = false, Completed = false, PendingConfirmations = [], DecidingConfirmId = null, Error = null, Notice = null
            });
        }
        bool interactive = request.Approve == true;
        bool terminal = false;
        try
        {
            owned.Token.ThrowIfCancellationRequested();
            await foreach (var item in scope.Api.SendChatTurnAsync(request, owned.Token).WithCancellation(owned.Token).ConfigureAwait(false))
            {
                owned.Token.ThrowIfCancellationRequested();
                Update(scope.Generation, s => Fold(s, item, request.Message, interactive));
                if (item.Event is "result" or "error" || (!interactive && item.Event == "confirm")) { terminal = true; break; }
            }
            if (!terminal)
                Update(scope.Generation, s => s with { CanRetry = true, Error = "The stream ended without a terminal result. The server outcome is unknown." });
        }
        catch (OperationCanceledException) when (owned.IsCancellationRequested)
        {
            Update(scope.Generation, s => s with { CanRetry = true, Notice = "Stopped receiving this turn. Its server outcome is not confirmed." });
        }
        catch (Exception error)
        {
            Update(scope.Generation, s => s with { CanRetry = !terminal, Error = Describe(error), Access = AccessAfterError(s.Access, error) });
        }
        finally
        {
            lock (Sync) { if (ReferenceEquals(turnCancellation, owned)) turnCancellation = null; }
            owned.Dispose();
            // The decision channel closes with the stream: a card left over
            // from an interactive turn could no longer be answered.
            Update(scope.Generation, s => s with
            {
                IsSending = false, DecidingConfirmId = null,
                PendingConfirmations = interactive ? Array.Empty<ChatEvent>() : s.PendingConfirmations
            });
        }
    }

    // One-time only. This client has no way to ask for a remembered decision.
    public async Task DecideConfirmationAsync(string confirmId, string decision, CancellationToken cancellation = default)
    {
        if (decision is not ("allow" or "deny")) throw new ArgumentException("Choose allow or deny.");
        var scope = Capture();
        string key;
        lock (Sync)
        {
            var state = Snapshot.Value;
            if (scope.Api is null || Snapshot.Generation != scope.Generation || !state.IsSending ||
                state.DecidingConfirmId is not null || string.IsNullOrWhiteSpace(state.AttemptKey) ||
                !state.PendingConfirmations.Any(item => item.ConfirmId == confirmId && ChatConfirmationCard.From(item).CanDecide)) return;
            key = state.AttemptKey!;
            Update(scope.Generation, s => s with { DecidingConfirmId = confirmId, Error = null });
        }
        using var linked = Link(scope, cancellation);
        try
        {
            await scope.Api.DecideChatConfirmationAsync(key, confirmId, decision, linked.Token).ConfigureAwait(false);
            // Only a server acknowledgement removes the card. The same turn
            // must still be current: a late receipt cannot touch a newer one.
            Update(scope.Generation, s => s.AttemptKey != key ? s : s with
            {
                DecidingConfirmId = null,
                PendingConfirmations = s.PendingConfirmations.Where(item => item.ConfirmId != confirmId).ToArray(),
                Notice = decision == "allow" ? "Allowed once. Waiting for the agent to continue." : "Denied. Waiting for the agent to continue."
            });
        }
        catch (Exception error)
        {
            Update(scope.Generation, s => s.AttemptKey != key ? s : s with
            {
                DecidingConfirmId = null, Access = AccessAfterError(s.Access, error),
                Error = Describe(error) + " Your decision was not confirmed."
            });
        }
    }

    private static IReadOnlyList<ChatEvent> WithoutConfirmation(IReadOnlyList<ChatEvent> pending, string? confirmId) =>
        pending.Where(item => item.ConfirmId != confirmId).ToArray();

    private static ChatState Fold(ChatState state, ChatEvent item, string userMessage, bool interactive)
    {
        if (!string.IsNullOrWhiteSpace(item.SessionId)) state = state with { SessionId = item.SessionId };
        return item.Event switch
        {
            "delta" => state with { AssistantText = state.AssistantText + (item.Text ?? "") },
            "message" when item.Role == "assistant" => state with { AssistantText = item.Text ?? state.AssistantText },
            "assistant" => state with { AssistantText = item.Text ?? state.AssistantText },
            "thinking" or "tool" or "tool_result" => state with { AssistantDetails = FoldDetails(state.AssistantDetails, item) },
            // Only a completed logical turn enters history. An uncertain
            // attempt retains its draft/key and cannot duplicate these rows
            // when its explicit retry eventually supplies the terminal result.
            "result" => state with
            {
                Messages = [.. state.Messages, new ChatMessage { Role = "user", Text = userMessage },
                    new ChatMessage { Role = "assistant", Text = state.AssistantText, Details = state.AssistantDetails.ToList() }],
                Completed = true, Draft = "", CanRetry = false, PendingConfirmations = [], DecidingConfirmId = null, Notice = null
            },
            "error" => state with
            {
                Error = string.IsNullOrWhiteSpace(item.Message) ? "The chat ended with an error." : item.Message, CanRetry = false,
                PendingConfirmations = interactive ? Array.Empty<ChatEvent>() : state.PendingConfirmations, DecidingConfirmId = null
            },
            // The same id asked again replaces its card rather than stacking.
            "confirm" when interactive => state with
            {
                PendingConfirmations = [.. WithoutConfirmation(state.PendingConfirmations, item.ConfirmId), item], CanRetry = false, Notice = null
            },
            "confirm" => state with { PendingConfirmations = [item], CanRetry = false, Notice = "This turn requires confirmation. Use a client that supports its confirmation channel." },
            // Answered somewhere else (on the Mac, or by a rule): the card goes away.
            "confirm_resolved" => state with
            {
                PendingConfirmations = WithoutConfirmation(state.PendingConfirmations, item.ConfirmId),
                DecidingConfirmId = state.DecidingConfirmId == item.ConfirmId ? null : state.DecidingConfirmId
            },
            _ => state
        };
    }

    private static IReadOnlyList<ChatDetail> FoldDetails(IReadOnlyList<ChatDetail> current, ChatEvent item)
    {
        var details = current.ToList();
        if (item.Event == "thinking")
        {
            if (details.LastOrDefault() is { Kind: "thinking" } prior)
                details[^1] = prior with { Text = prior.Text + (item.Text ?? "") };
            else details.Add(new() { Kind = "thinking", Title = "Thinking", Text = item.Text ?? "" });
            return details;
        }
        int match = !string.IsNullOrWhiteSpace(item.ToolId)
            ? details.FindIndex(detail => detail.Kind == "tool" && detail.CorrelationID == item.ToolId)
            : item.Event == "tool_result" ? details.FindLastIndex(detail => detail.Kind == "tool" &&
                string.IsNullOrEmpty(detail.CorrelationID) && detail.Output is null) : -1;
        var tool = match >= 0 ? details[match] : new ChatDetail
        {
            Kind = "tool", CorrelationID = item.ToolId, Title = item.Tool ?? "Tool call"
        };
        tool = item.Event == "tool_result"
            ? tool with { Output = item.Text ?? item.Message ?? "", Failed = tool.Failed || item.ToolError == true,
                FilePath = item.FilePath ?? tool.FilePath }
            : tool with { Title = item.Tool ?? tool.Title, Text = item.ToolInput ?? item.Text ?? tool.Text,
                FilePath = item.FilePath ?? tool.FilePath };
        if (match >= 0) details[match] = tool;
        else details.Add(tool);
        return details;
    }
}
