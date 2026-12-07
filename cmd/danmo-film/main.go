package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	genadapt "github.com/danmo-ai/danmo-film/core/adapter/gen"
	httpapi "github.com/danmo-ai/danmo-film/core/adapter/http"
	llmadapt "github.com/danmo-ai/danmo-film/core/adapter/llm"
	blenderpreviz "github.com/danmo-ai/danmo-film/core/adapter/previz/blender"
	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/runtimepaths"
	"github.com/danmo-ai/danmo-film/core/service/jobs"
	"github.com/danmo-ai/danmo-film/core/service/productionpreviz"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/library"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func main() {
	settings, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	db, err := sqlite.Open(runtimepaths.FilmDBPath())
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	llm, err := llmadapt.Resolve(settings)
	if err != nil {
		log.Fatal(err)
	}
	gen, err := genadapt.Resolve(settings)
	if err != nil {
		log.Fatal(err)
	}

	workspace := runtimepaths.WorkspaceDir()
	assets := sqlite.NewAssetStore(db, runtimepaths.FilmAssetsRoot())
	episodes := library.NewEpisodeStore(workspace)
	series := library.NewSeriesStore(workspace)
	records := library.NewProductionStore(workspace)
	jobStore := jsonl.NewJobStore(workspace)
	modelCalls := jsonl.NewModelCallStore(workspace)

	app := &httpapi.App{
		Settings:   settings,
		Assets:     assets,
		Episodes:   episodes,
		Series:     series,
		Activity:   jsonl.NewActivityStore(workspace),
		ModelCalls: modelCalls,
		Jobs:       jobStore,
		Records:    records,
		Gen:        gen,
		LLM:        llm,
	}

	// One reconciler owns every async terminal transition. Settings hot-swaps
	// replace the provider, so it resolves through the app getter each tick.
	production := scriptparse.NewProductionService(workspace, records, episodes, series, llm, modelCalls)
	production.Assets = assets
	production.Jobs = jobStore
	previzService := &productionpreviz.Service{ProductionService: production}
	previzRunner := blenderpreviz.Runner{ScriptPath: "scripts/spatial_previz.py"}
	reconciler := &jobs.Reconciler{
		Jobs:    jobStore,
		Calls:   modelCalls,
		Records: records,
		Assets:  assets,
		Gen:     app.Generation,
		Project: &jobs.Projector{
			Episodes: episodes,
			Series:   series,
			Now:      func() string { return time.Now().UTC().Format(time.RFC3339Nano) },
		},
		OwnerID: production.InstanceID,
		ResumeParse: func(ctx context.Context, job port.Job) error {
			if job.Kind == port.JobKindPreviz || job.Phase == "previz" {
				return previzService.ResumePrevizJob(ctx, job, previzRunner)
			}
			return production.ResumeBlueprintJob(ctx, job)
		},
		IngestGroup: func(ctx context.Context, episodeID, groupID string, provider port.GenerationProvider, store port.AssetStore) (*port.OmniTask, error) {
			return production.IngestGroupTake(ctx, episodeID, groupID, provider, store)
		},
		Logf: log.Printf,
	}

	if adopted, adoptErr := jobs.AdoptInflight(records, jobStore); adoptErr != nil {
		log.Printf("jobs: adopt in-flight groups: %v", adoptErr)
	} else if adopted > 0 {
		log.Printf("jobs: adopted %d in-flight shot group(s)", adopted)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go reconciler.Run(ctx)

	r := httpapi.NewRouter(app)
	host := first(os.Getenv("DQ_HTTP_HOST"), os.Getenv("DANMO_FILM_HOST"), "127.0.0.1")
	port := first(os.Getenv("DQ_BACKEND_PORT"), os.Getenv("DANMO_FILM_PORT"), "7803")
	addr := host + ":" + port
	log.Printf("Danmo Film API http://%s", addr)
	if err := r.Run(addr); err != nil {
		log.Fatal(err)
	}
}

func first(vals ...string) string {
	for _, val := range vals {
		if val != "" {
			return val
		}
	}
	return ""
}
