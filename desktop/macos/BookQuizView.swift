import SwiftUI

/// A chapter's questions to check the reader's understanding: choices checked
/// at once, answers in the reader's own words checked by the AI model, and
/// each question opening the passages that answer it.
struct BookQuizView: View {
    @ObservedObject var quiz: BookQuizKeeper
    @ObservedObject var wiki: BookWikiKeeper
    let chapter: BookWiki.Chapter
    /// The chapter's knowledge page; nil until it is written, as making questions does first.
    let page: BookWiki.ChapterPage?
    /// The AI model chosen in Settings, if one is set up.
    let model: String?
    let tint: Color
    /// Whether 1 to 4 can answer a choice question: not while typing elsewhere, as in the search field.
    var numberKeys = true
    let back: () -> Void
    let open: (BookPassageIndex.Match) -> Void
    /// The written answer being typed, so ⌘↩ checks it and digits type into it.
    @FocusState private var editing: UUID?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 22) {
                VStack(alignment: .leading, spacing: 6) {
                    Button(action: back) {
                        Label(words("Knowledge Page", "知识页"), systemImage: "chevron.backward")
                    }
                    .buttonStyle(.link)
                    .font(.caption)
                    Text(words("Check Your Understanding", "理解自检"))
                        .font(.title2.weight(.semibold))
                        .accessibilityAddTraits(.isHeader)
                    Text(chapter.title)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
                if let current = quiz.quiz(for: chapter) {
                    questions(current)
                } else {
                    start
                }
                if let problem = quiz.problem(in: chapter.chapter) {
                    HStack(alignment: .firstTextBaseline) {
                        Label(problem, systemImage: "exclamationmark.triangle")
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer()
                        Button { quiz.dismissProblem() } label: { Image(systemName: "xmark") }
                            .buttonStyle(.borderless)
                            .accessibilityLabel(words("Dismiss", "关闭"))
                    }
                }
            }
            .frame(maxWidth: 640, alignment: .leading)
            .padding(.horizontal, 32)
            .padding(.vertical, 28)
            .frame(maxWidth: .infinity)
        }
    }

    // MARK: - Before any questions

    @ViewBuilder
    private var start: some View {
        VStack(alignment: .leading, spacing: 12) {
            if quiz.isOutdated(chapter) {
                Text(words("This chapter has changed since its questions were made.", "这一章在出题之后有过改动。"))
                    .foregroundStyle(.secondary)
            }
            if page == nil {
                Text(words("This chapter has no knowledge page yet. Making questions writes it first: a short summary and notes on the chapter’s concepts, each citing the passage it comes from.",
                           "这一章还没有知识页。出题前会先写知识页：本章摘要和概念笔记，每句都注明出处。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Text(words("\(ChapterQuiz.Request.choiceCount + ChapterQuiz.Request.writtenCount) questions on the chapter’s main ideas, made from the passages its knowledge page cites. Choices are checked at once; answers in your own words are checked against the book. Every question opens the passages that answer it.",
                       "根据本章知识页引用的原文，就本章要点出 \(ChapterQuiz.Request.choiceCount + ChapterQuiz.Request.writtenCount) 道题。选择题当场判分；用自己的话作答的题目，会对照原文批改。每道题都能打开答案所在的原文。"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if model == nil {
                Text(words("Choose an AI model in Settings to make questions.", "在设置中选择 AI 模型后即可出题。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
            } else {
                makeButton(page == nil ? words("Write Page and Make Questions", "写知识页并出题") : words("Make Questions", "出题"))
            }
        }
    }

    @ViewBuilder
    private func makeButton(_ title: String) -> some View {
        if quiz.making == chapter.chapter {
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text(quiz.writingPage == chapter.chapter ? words("Writing the knowledge page…", "正在写知识页…")
                     : words("Making questions…", "正在出题…"))
                    .foregroundStyle(.secondary)
            }
            .font(.callout)
        } else {
            let tokens = quiz.estimatedTokens(for: chapter, with: wiki)
            Button { quiz.make(chapter, with: wiki) } label: {
                Label(words("\(title) · about \(tokens.formatted(.number.notation(.compactName))) tokens",
                            "\(title) · 约 \(tokens.formatted(.number.notation(.compactName))) token"),
                      systemImage: "sparkles")
            }
            .disabled(quiz.making != nil || model == nil || (page == nil && wiki.isWriting))
            .help(model.map { words("\($0) reads the passages and writes the questions. They stay on this Mac.",
                                    "由 \($0) 阅读原文并出题。题目只保存在这台 Mac 上。") } ?? "")
        }
    }

    // MARK: - The questions

    private func questions(_ current: ChapterQuiz) -> some View {
        VStack(alignment: .leading, spacing: 26) {
            HStack(spacing: 8) {
                KnowledgeAIBadge()
                Text(words("Questions by \(current.model), \(current.written.formatted(.relative(presentation: .named)))",
                           "由 \(current.model) 出题于\(current.written.formatted(.relative(presentation: .named)))"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            .padding(.top, -14)
            // Number keys answer the first choice question still open.
            let nextChoice = current.questions.first { $0.kind == .choice && current.answer(to: $0) == nil }?.id
            ForEach(Array(current.questions.enumerated()), id: \.element.id) { number, question in
                QuestionCard(number: number + 1, question: question, answer: current.answer(to: question),
                             checking: quiz.checking.contains(question.id), canCheck: model != nil, tint: tint,
                             takesNumberKeys: numberKeys && editing == nil && question.id == nextChoice, editing: $editing,
                             choose: { quiz.choose($0, for: question, in: chapter.chapter) },
                             check: { quiz.check($0, for: question, in: chapter.chapter,
                                                 passages: wiki.passages(for: question.citations)) },
                             again: { quiz.clear(question, in: chapter.chapter) },
                             openSource: openSource(of: question))
            }
            footer(current)
        }
    }

    private func openSource(of question: ChapterQuiz.Question) -> (() -> Void)? {
        guard let match = question.citations.lazy.compactMap(wiki.match(for:)).first else { return nil }
        return { open(match) }
    }

    private func footer(_ current: ChapterQuiz) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Divider()
            if current.isFinished {
                let score = current.score
                Text(scoreLine(score, of: current.questions.count))
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
            }
            HStack(spacing: 12) {
                if !current.answers.isEmpty {
                    Button(words("Answer Again", "重新作答")) { quiz.clear(in: chapter.chapter) }
                }
                if model != nil {
                    makeButton(words("New Questions", "换一组题"))
                }
            }
        }
    }

    private func scoreLine(_ score: (right: Int, partly: Int, wrong: Int), of total: Int) -> String {
        if score.right == total { return words("All \(total) right.", "全部答对，共 \(total) 题。") }
        var parts = [words("\(score.right) of \(total) right", "答对 \(score.right) 题，共 \(total) 题")]
        if score.partly > 0 { parts.append(words("\(score.partly) partly", "部分正确 \(score.partly) 题")) }
        return parts.joined(separator: words(", ", "，")) + words(". Open a question’s passage to read it again.",
                                                                    "。可打开题目的出处重读。")
    }
}

/// One question: its options or a box to answer in, then how the answer did.
private struct QuestionCard: View {
    let number: Int
    let question: ChapterQuiz.Question
    let answer: ChapterQuiz.Answer?
    let checking: Bool
    let canCheck: Bool
    let tint: Color
    let takesNumberKeys: Bool
    let editing: FocusState<UUID?>.Binding
    let choose: (Int) -> Void
    let check: (String) -> Void
    let again: () -> Void
    let openSource: (() -> Void)?
    @State private var draft = ""
    @State private var showsModelAnswer = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text("\(number).")
                    .font(.body.weight(.semibold).monospacedDigit())
                    .foregroundStyle(.secondary)
                Text(question.prompt)
                    .font(.body.weight(.semibold))
                    .fixedSize(horizontal: false, vertical: true)
            }
            .accessibilityElement(children: .combine)
            switch question.kind {
            case .choice: choices
            case .written: written
            }
            if let answer {
                result(answer)
            }
        }
        .onAppear { draft = answer?.text ?? "" }
        .onChange(of: answer?.text) { draft = $0 ?? draft }
    }

    // MARK: Choices

    private var choices: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(question.options.enumerated()), id: \.offset) { index, option in
                let state = optionState(index)
                Button { choose(index) } label: {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Image(systemName: state.symbol)
                            .foregroundStyle(state.color ?? .secondary)
                            .accessibilityHidden(true)
                        Text(option)
                            .foregroundStyle(.primary)
                            .multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 0)
                        if numberKey(index) != nil {
                            Text("\(index + 1)")
                                .font(.caption.monospacedDigit())
                                .foregroundStyle(.tertiary)
                                .padding(.horizontal, 5)
                                .overlay(RoundedRectangle(cornerRadius: ReaderLook.cornerSmall).strokeBorder(.tertiary.opacity(0.6)))
                                .accessibilityHidden(true)
                        }
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 7)
                    .background((state.color ?? .clear).opacity(0.1), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                    .overlay(RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).strokeBorder(.primary.opacity(answer == nil ? 0.12 : 0)))
                    .contentShape(Rectangle())
                }
                .buttonStyle(KnowledgeStatementStyle())
                .disabled(answer != nil)
                .keyboardShortcut(numberKey(index))
                .accessibilityLabel(option)
                .accessibilityValue(state.label)
            }
        }
    }

    private func numberKey(_ index: Int) -> KeyboardShortcut? {
        guard takesNumberKeys, answer == nil, index < 9 else { return nil }
        return KeyboardShortcut(KeyEquivalent(Character("\(index + 1)")), modifiers: [])
    }

    private struct OptionState {
        let symbol: String
        let color: Color?
        let label: String
    }

    private func optionState(_ index: Int) -> OptionState {
        guard let answer else { return OptionState(symbol: "circle", color: nil, label: "") }
        if index == question.correct {
            return OptionState(symbol: "checkmark.circle.fill", color: .green, label: words("Right answer", "正确答案"))
        }
        if index == answer.choice {
            return OptionState(symbol: "xmark.circle.fill", color: .red, label: words("Your answer", "你的选择"))
        }
        return OptionState(symbol: "circle", color: nil, label: "")
    }

    // MARK: Written answers

    @ViewBuilder
    private var written: some View {
        if answer == nil {
            VStack(alignment: .leading, spacing: 8) {
                TextEditor(text: $draft)
                    .font(.body)
                    .frame(minHeight: 64)
                    .scrollContentBackground(.hidden)
                    .padding(6)
                    .background(Color(nsColor: .controlBackgroundColor), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                    .overlay(RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).strokeBorder(.primary.opacity(0.15)))
                    .disabled(checking)
                    .focused(editing, equals: question.id)
                    .accessibilityLabel(words("Your answer", "你的回答"))
                HStack(spacing: 10) {
                    if checking {
                        ProgressView().controlSize(.small)
                        Text(words("Checking against the book…", "正在对照原文批改…"))
                            .font(.callout)
                            .foregroundStyle(.secondary)
                    } else {
                        Button(words("Check Answer", "批改")) { check(draft) }
                            .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !canCheck)
                            .keyboardShortcut(editing.wrappedValue == question.id ? KeyboardShortcut(.return, modifiers: .command) : nil)
                            .help(canCheck ? words("The AI model checks your answer against the passages that answer the question (⌘↩).",
                                                   "AI 模型会对照答案所在的原文批改（⌘↩）。")
                                  : words("Choose an AI model in Settings to check answers.", "在设置中选择 AI 模型后即可批改。"))
                    }
                }
            }
        } else if let text = answer?.text {
            Text(text)
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 10)
                .padding(.vertical, 7)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                .accessibilityLabel(words("Your answer: \(text)", "你的回答：\(text)"))
        }
    }

    // MARK: How it did

    private func result(_ answer: ChapterQuiz.Answer) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: symbol(answer.verdict))
                    .accessibilityHidden(true)
                Text(verdict(answer.verdict)).font(.callout.weight(.semibold))
            }
            .foregroundStyle(color(answer.verdict))
            if let feedback = answer.feedback {
                Text(feedback)
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
            } else if question.kind == .choice, !question.explanation.isEmpty {
                Text(question.explanation)
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if question.kind == .written, showsModelAnswer {
                Text(question.explanation)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.leading, 10)
                    .overlay(alignment: .leading) { Rectangle().fill(tint.opacity(0.5)).frame(width: 2) }
            }
            HStack(spacing: 14) {
                if let openSource {
                    Button(words("Read the Passage", "查看原文"), action: openSource)
                }
                if question.kind == .written {
                    Button(showsModelAnswer ? words("Hide Model Answer", "收起参考答案") : words("Model Answer", "参考答案")) {
                        showsModelAnswer.toggle()
                    }
                }
                if question.kind == .written {
                    Button(words("Answer Again", "重新作答"), action: again)
                }
            }
            .buttonStyle(.link)
            .font(.callout)
        }
        .padding(.leading, 2)
        .transition(.opacity)
    }

    private func symbol(_ verdict: ChapterQuiz.Answer.Verdict) -> String {
        switch verdict {
        case .right: "checkmark.circle.fill"
        case .partly: "circle.lefthalf.filled"
        case .wrong: "xmark.circle.fill"
        }
    }

    private func color(_ verdict: ChapterQuiz.Answer.Verdict) -> Color {
        switch verdict {
        case .right: .green
        case .partly: .orange
        case .wrong: .red
        }
    }

    private func verdict(_ verdict: ChapterQuiz.Answer.Verdict) -> String {
        switch verdict {
        case .right: words("Right", "正确")
        case .partly: words("Partly right", "部分正确")
        case .wrong: words("Not quite", "不太对")
        }
    }
}
