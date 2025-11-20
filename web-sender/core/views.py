from django.shortcuts import render
from django.contrib.auth import get_user_model
from django.core.paginator import Paginator

from files.models import File
from sharing.models import Transfer


def home_page_view(request):
    user = request.user

    if user.is_authenticated:
        files_qs = File.objects.filter(owner=user).order_by("-uploaded_at")
        files_count = files_qs.count()
        share_users = get_user_model().objects.filter(is_superuser=False).order_by("username")

        transfers_qs = Transfer.objects.filter(from_user=user).order_by('-created_at')
        transfers_count = transfers_qs.count()

        # Sent tab pagination
        transfer_page_number = request.GET.get("tpage") or 1
        transfers = Paginator(transfers_qs, 10).get_page(transfer_page_number)

        # All tab pagination (files + transfers)
        combined_items = (
            [{"kind": "file", "obj": f, "ts": f.uploaded_at} for f in files_qs] +
            [{"kind": "transfer", "obj": t, "ts": t.created_at} for t in transfers_qs]
        )
        combined_items.sort(key=lambda item: item["ts"], reverse=True)
        all_page_number = request.GET.get("apage") or 1
        all_items = Paginator(combined_items, 10).get_page(all_page_number)
    else:
        files_qs = []
        files_count = 0
        share_users = []
        transfers = []
        transfers_count = 0
        all_items = []

    context = {
        "files": files_qs,
        "files_count": files_count,
        "share_users": share_users,
        "transfers": transfers,
        "transfers_count": transfers_count,
        "all_items": all_items,
    }
    return render(request, "dashboard.html", context)
